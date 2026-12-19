package multiplayer

import (
	"encoding/json"
	"testing"
	"time"

	"doproj/internal/models"

	"github.com/gorilla/websocket"
)

func newTestMatch(t *testing.T) (*Match, *websocket.Conn, *websocket.Conn) {
	t.Helper()
	m, server1, server2, _, _ := newTestMatchWithInbox(t)
	return m, server1, server2
}

// newTestMatchWithInbox also returns what each player's browser receives.
func newTestMatchWithInbox(t *testing.T) (*Match, *websocket.Conn, *websocket.Conn, <-chan ServerMessage, <-chan ServerMessage) {
	t.Helper()
	client1, server1, cleanup1 := dialPair(t)
	client2, server2, cleanup2 := dialPair(t)
	t.Cleanup(cleanup1)
	t.Cleanup(cleanup2)
	// Read everything the server writes so sends never stall.
	inbox1 := make(chan ServerMessage, 64)
	inbox2 := make(chan ServerMessage, 64)
	for i, c := range []*websocket.Conn{client1, client2} {
		inbox := []chan ServerMessage{inbox1, inbox2}[i]
		go func(c *websocket.Conn) {
			for {
				var msg ServerMessage
				if err := c.ReadJSON(&msg); err != nil {
					return
				}
				select {
				case inbox <- msg:
				default:
				}
			}
		}(c)
	}
	p1 := &Player{ID: 1, Name: "a", Conn: server1}
	p2 := &Player{ID: 2, Name: "b", Conn: server2}
	m := NewMatch(&models.MultiplayerMatch{Player1ID: 1, Player2ID: 2, Status: models.StatusPlaying},
		[]*Player{p1, p2}, &models.Puzzle{ID: 1, HeroID: 9}, nil, nil, "str", nil)
	t.Cleanup(m.cancel)
	return m, server1, server2, inbox1, inbox2
}

// nextOfType waits for the first message of the given type.
func nextOfType(t *testing.T, inbox <-chan ServerMessage, want MessageType) map[string]interface{} {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case msg := <-inbox:
			if msg.Type != want {
				continue
			}
			raw, _ := json.Marshal(msg.Payload)
			var payload map[string]interface{}
			_ = json.Unmarshal(raw, &payload)
			return payload
		case <-timeout:
			t.Fatalf("no %s message received", want)
			return nil
		}
	}
}

// A grace timer from an earlier disconnect must not forfeit a player who
// reconnected and then dropped again: only the latest timer counts.
func TestStaleGraceTimerDoesNotForfeit(t *testing.T) {
	m, server1, _ := newTestMatch(t)
	_, replacement, cleanup := dialPair(t)
	defer cleanup()

	m.handleDisconnect(1, server1)
	firstSeq := m.disconnectSeq[1]
	if !m.handleReconnect(1, replacement) {
		t.Fatal("reconnect rejected")
	}
	m.handleDisconnect(1, replacement)

	m.handleGraceExpired(1, firstSeq)
	if m.IsOver() {
		t.Fatal("stale grace timer ended the match")
	}
	m.handleGraceExpired(1, m.disconnectSeq[1])
	if !m.IsOver() || m.DBMatch.WinnerID != 2 {
		t.Fatalf("over=%v winner=%d, want player 2 to win", m.IsOver(), m.DBMatch.WinnerID)
	}
}

func TestReconnectToFinishedMatchIsRejected(t *testing.T) {
	m, _, _ := newTestMatch(t)
	m.StartGame()
	m.Abort()

	_, conn, cleanup := dialPair(t)
	defer cleanup()
	if m.RequestReconnect(&Player{ID: 1, Name: "a", Conn: conn}) {
		t.Fatal("reconnect to a finished match was accepted")
	}
	if m.DBMatch.Status != models.StatusAborted {
		t.Fatalf("status = %q, want aborted", m.DBMatch.Status)
	}
}

func TestFastestCorrectGuessWins(t *testing.T) {
	m, _, _ := newTestMatch(t)
	m.CurrentPhase = 1
	m.phaseOpen = true
	m.handleGuess(2, 9)
	m.handleGuess(1, 9) // both correct; player 2 locked in first
	if !m.IsOver() || m.DBMatch.WinnerID != 2 {
		t.Fatalf("over=%v winner=%d, want player 2", m.IsOver(), m.DBMatch.WinnerID)
	}
}

func TestWrongGuessesAccumulate(t *testing.T) {
	m, _, _ := newTestMatch(t)
	m.CurrentPhase = 1
	m.phaseOpen = true
	m.handleGuess(1, 3)
	m.handleGuess(2, 4)
	if m.IsOver() {
		t.Fatal("match ended without a correct guess")
	}
	if got := m.WrongGuesses["a"]; len(got) != 1 || got[0] != 3 {
		t.Fatalf("wrong guesses for a = %v", got)
	}
}

// Both players must hear the same clip for a missed round and for the end.
func TestDuelSoundsAreSharedByBothPlayers(t *testing.T) {
	m, _, _, inbox1, inbox2 := newTestMatchWithInbox(t)
	m.CurrentPhase = 1
	m.phaseOpen = true
	m.handleGuess(1, 3)
	m.handleGuess(2, 4)

	r1 := nextOfType(t, inbox1, MsgTypePhaseResults)
	r2 := nextOfType(t, inbox2, MsgTypePhaseResults)
	if r1["sound"] == nil || r1["sound"] == "" || r1["sound"] != r2["sound"] {
		t.Fatalf("round sounds = %v / %v, want the same non-empty clip", r1["sound"], r2["sound"])
	}

	m.CurrentPhase = 2
	m.phaseOpen = true
	m.CurrentGuesses = make(map[uint]Guess)
	m.handleGuess(1, 9)
	m.handleGuess(2, 5)
	g1 := nextOfType(t, inbox1, MsgTypeGameOver)
	g2 := nextOfType(t, inbox2, MsgTypeGameOver)
	if g1["sound"] == nil || g1["sound"] != g2["sound"] {
		t.Fatalf("game-over sounds = %v / %v, want the same clip", g1["sound"], g2["sound"])
	}
}

func TestSoundBagPlaysEveryClipBeforeRepeating(t *testing.T) {
	bag := newSoundBag()
	pool := []string{"a", "b", "c", "d"}
	for cycle := 0; cycle < 3; cycle++ {
		seen := map[string]bool{}
		for range pool {
			seen[bag.pick(&pool)] = true
		}
		if len(seen) != len(pool) {
			t.Fatalf("cycle %d played %v, want every clip once", cycle, seen)
		}
	}
}
