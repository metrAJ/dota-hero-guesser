package multiplayer

import (
	"context"
	"doproj/internal/models"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type fakeMultiRepo struct {
	puzzleErr error
	puzzle    *models.Puzzle
}

func (f *fakeMultiRepo) CreateMultiplayerMatch(_ context.Context, match *models.MultiplayerMatch) error {
	match.ID = 11
	return nil
}

func (f *fakeMultiRepo) FinishMultiplayerMatch(context.Context, *models.MultiplayerMatch) error {
	return nil
}

func (f *fakeMultiRepo) FindUnplayedMutualPuzzle(context.Context, uint, uint) (*models.Puzzle, error) {
	if f.puzzleErr != nil {
		return nil, f.puzzleErr
	}
	if f.puzzle == nil {
		return &models.Puzzle{ID: 1, HeroID: 1}, nil
	}
	return f.puzzle, nil
}

func (f *fakeMultiRepo) GetItemsByIDs(context.Context, []int64) ([]models.Item, error) {
	return []models.Item{}, nil
}

func (f *fakeMultiRepo) GetUserByID(_ context.Context, userID uint) (*models.User, error) {
	return &models.User{ID: userID, Username: "player"}, nil
}

func (f *fakeMultiRepo) GetHeroByID(context.Context, uint) (*models.Hero, error) {
	return &models.Hero{ID: 1, Name: "Axe", Type: "str"}, nil
}

func dialPair(t *testing.T) (*websocket.Conn, *websocket.Conn, func()) {
	t.Helper()
	serverConnCh := make(chan *websocket.Conn, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnCh <- conn
	}))
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		srv.Close()
		t.Fatalf("dial: %v", err)
	}
	serverConn := <-serverConnCh
	cleanup := func() {
		_ = client.Close()
		_ = serverConn.Close()
		srv.Close()
	}
	return client, serverConn, cleanup
}

func waitForQueue(t *testing.T, mm *Matchmaker, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mm.mu.Lock()
		got := len(mm.waiting)
		mm.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	mm.mu.Lock()
	got := len(mm.waiting)
	mm.mu.Unlock()
	t.Fatalf("queue length = %d, want %d", got, want)
}

func TestLeaveQueueRemovesPlayer(t *testing.T) {
	mm := NewMatchmaker(&fakeMultiRepo{})
	client, serverConn, cleanup := dialPair(t)
	defer cleanup()

	mm.AddPlayer(&Player{ID: 1, Name: "a", Conn: serverConn})
	waitForQueue(t, mm, 1)

	if err := client.WriteJSON(ClientMessage{Type: MsgTypeLeaveQueue}); err != nil {
		t.Fatal(err)
	}
	waitForQueue(t, mm, 0)
}

func TestCloseRemovesPlayerFromQueue(t *testing.T) {
	mm := NewMatchmaker(&fakeMultiRepo{})
	client, serverConn, cleanup := dialPair(t)
	defer func() {
		_ = serverConn.Close()
		cleanup()
	}()

	mm.AddPlayer(&Player{ID: 2, Name: "b", Conn: serverConn})
	waitForQueue(t, mm, 1)
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	waitForQueue(t, mm, 0)
}

func TestTwoPlayersReachMatchFoundWithoutGuess(t *testing.T) {
	mm := NewMatchmaker(&fakeMultiRepo{})
	client1, server1, cleanup1 := dialPair(t)
	client2, server2, cleanup2 := dialPair(t)
	defer func() {
		mm.AbortActiveMatches()
		time.Sleep(50 * time.Millisecond)
		cleanup1()
		cleanup2()
	}()

	found1 := make(chan readResult, 1)
	found2 := make(chan readResult, 1)
	go func() { found1 <- readUntilType(client1, MsgTypeMatchFound) }()
	go func() { found2 <- readUntilType(client2, MsgTypeMatchFound) }()

	mm.AddPlayer(&Player{ID: 1, Name: "a", Conn: server1})
	mm.AddPlayer(&Player{ID: 2, Name: "b", Conn: server2})

	select {
	case result := <-found1:
		if result.err != nil {
			t.Fatalf("player 1: %v", result.err)
		}
		if result.msg.Type != MsgTypeMatchFound {
			t.Fatalf("player 1 got %s", result.msg.Type)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("player 1 did not receive match_found")
	}
	select {
	case result := <-found2:
		if result.err != nil {
			t.Fatalf("player 2: %v", result.err)
		}
		if result.msg.Type != MsgTypeMatchFound {
			t.Fatalf("player 2 got %s", result.msg.Type)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("player 2 did not receive match_found")
	}
}

type readResult struct {
	msg ServerMessage
	err error
}

func readUntilType(conn *websocket.Conn, want MessageType) readResult {
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var msg ServerMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return readResult{err: err}
		}
		if msg.Type == want {
			return readResult{msg: msg}
		}
	}
}

func TestFailedPuzzleReturnsPlayersToQueue(t *testing.T) {
	mm := NewMatchmaker(&fakeMultiRepo{puzzleErr: errors.New("no puzzle")})
	client1, server1, cleanup1 := dialPair(t)
	client2, server2, cleanup2 := dialPair(t)
	defer func() {
		cleanup1()
		cleanup2()
	}()

	go func() { _, _ = readMessage(client1) }()
	go func() { _, _ = readMessage(client2) }()

	mm.AddPlayer(&Player{ID: 1, Name: "a", Conn: server1})
	mm.AddPlayer(&Player{ID: 2, Name: "b", Conn: server2})
	waitForQueue(t, mm, 2)
}

func readMessage(conn *websocket.Conn) (ServerMessage, error) {
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var msg ServerMessage
	err := conn.ReadJSON(&msg)
	return msg, err
}
