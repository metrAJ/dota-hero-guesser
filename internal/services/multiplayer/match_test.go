package multiplayer

import (
	"testing"

	"doproj/internal/models"

	"github.com/gorilla/websocket"
)

func newTestMatch(t *testing.T) (*Match, *websocket.Conn, *websocket.Conn) {
	t.Helper()
	client1, server1, cleanup1 := dialPair(t)
	client2, server2, cleanup2 := dialPair(t)
	t.Cleanup(cleanup1)
	t.Cleanup(cleanup2)
	// Drain what the server writes so sends never stall.
	for _, c := range []*websocket.Conn{client1, client2} {
		go func(c *websocket.Conn) {
			for {
				if _, _, err := c.ReadMessage(); err != nil {
					return
				}
			}
		}(c)
	}
	p1 := &Player{ID: 1, Name: "a", Conn: server1}
	p2 := &Player{ID: 2, Name: "b", Conn: server2}
	m := NewMatch(&models.MultiplayerMatch{Player1ID: 1, Player2ID: 2, Status: models.StatusPlaying},
		[]*Player{p1, p2}, &models.Puzzle{ID: 1, HeroID: 9}, nil, nil, "str", nil)
	t.Cleanup(m.cancel)
	return m, server1, server2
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
