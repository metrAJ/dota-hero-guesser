package multiplayer

import (
	"context"
	"log"
	"sync"
	"time"

	"doproj/internal/models"

	"github.com/gorilla/websocket"
)

// Keepalive: the server pings every pingPeriod and drops a connection that
// has sent nothing (not even a pong) for pongWait. Browsers answer pings
// automatically. Without this a dead peer is never noticed, and proxies
// close sockets that sit idle in the queue.
const (
	pongWait   = 60 * time.Second
	pingPeriod = pongWait * 9 / 10
	dbTimeout  = 10 * time.Second
)

const requeueMessage = "Could not start the match. Re-entering queue..."

type MultiplayerRepository interface {
	CreateMultiplayerMatch(ctx context.Context, match *models.MultiplayerMatch) error
	FinishMultiplayerMatch(ctx context.Context, match *models.MultiplayerMatch) error
	FindUnplayedMutualPuzzle(ctx context.Context, p1ID, p2ID uint) (*models.Puzzle, error)
	GetItemsByIDs(ctx context.Context, itemIDs []int64) ([]models.Item, error)
	GetUserByID(ctx context.Context, userID uint) (*models.User, error)
	GetHeroByID(ctx context.Context, heroID uint) (*models.Hero, error)
}

type Matchmaker struct {
	repo          MultiplayerRepository
	mu            sync.Mutex
	waiting       []*Player
	activeMatches map[uint]*Match // by player ID
}

type queueAction struct {
	opponent *Player
	replaced *Player
	rejoin   *Match
	queued   bool
}

func NewMatchmaker(repo MultiplayerRepository) *Matchmaker {
	return &Matchmaker{
		repo:          repo,
		activeMatches: make(map[uint]*Match),
	}
}

func (m *Matchmaker) GetUserNameByID(ctx context.Context, userID uint) (string, error) {
	user, err := m.repo.GetUserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return user.Username, nil
}

func (m *Matchmaker) RemovePlayer(player *Player) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeWaitingLocked(player)
}

func (m *Matchmaker) removeWaitingLocked(player *Player) {
	if player == nil {
		return
	}
	for i, waiting := range m.waiting {
		if waiting == player {
			m.waiting = append(m.waiting[:i], m.waiting[i+1:]...)
			log.Printf("Player %d left the matchmaking queue", player.ID)
			return
		}
	}
}

// AddPlayer takes over a freshly upgraded connection: it rejoins the player's
// active duel, pairs them with someone waiting, or queues them.
func (m *Matchmaker) AddPlayer(player *Player) {
	if player == nil || player.Conn == nil {
		return
	}
	player.queueState.Store(queueReady)
	player.closed.Store(false)
	player.match.Store(nil)

	action := m.place(player)
	if action.rejoin != nil {
		if action.rejoin.RequestReconnect(player) {
			player.match.Store(action.rejoin)
			go m.serveConn(player, player.Conn)
			return
		}
		// The duel ended while we were rejoining it; queue up instead.
		action = m.place(player)
	}
	if action.replaced != nil {
		// The same user queued again from another tab; the newest one wins.
		_ = action.replaced.Conn.Close()
	}
	switch {
	case action.opponent != nil:
		player.queueState.Store(queueClaimed)
		go m.serveConn(player, player.Conn)
		go m.startMatch(action.opponent, player)
	case action.queued:
		go m.serveConn(player, player.Conn)
		m.notifyPlayer(player, MsgTypeWaitingForMatch, "Waiting for an opponent.")
	}
}

func (m *Matchmaker) place(player *Player) queueAction {
	m.mu.Lock()
	defer m.mu.Unlock()

	if match, exists := m.activeMatches[player.ID]; exists && !match.IsOver() {
		log.Printf("Player %d reconnecting to active match", player.ID)
		return queueAction{rejoin: match}
	}

	for i, waiting := range m.waiting {
		if waiting.ID != player.ID {
			continue
		}
		m.waiting[i] = player
		if waiting.tryClaim() {
			return queueAction{replaced: waiting, queued: true}
		}
		return queueAction{queued: true}
	}

	for len(m.waiting) > 0 {
		opponent := m.waiting[0]
		m.waiting = m.waiting[1:]
		if opponent.tryClaim() {
			return queueAction{opponent: opponent}
		}
	}

	m.waiting = append(m.waiting, player)
	log.Printf("Player %d is waiting for an opponent", player.ID)
	return queueAction{queued: true}
}

// serveConn is the only reader for this socket. The same loop stays up from
// the queue into the match, so the connection is never read concurrently.
func (m *Matchmaker) serveConn(player *Player, conn *websocket.Conn) {
	stopKeepAlive := startKeepAlive(conn)
	defer stopKeepAlive()
	defer m.finishConn(player, conn)

	for {
		var msg ClientMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		if match := player.match.Load(); match != nil {
			if msg.Type != MsgTypeGuess || match.IsOver() {
				continue
			}
			if !match.send(GameEvent{Type: EventGuess, PlayerID: player.ID, HeroID: msg.HeroID, Conn: conn}) {
				return
			}
			continue
		}
		if msg.Type == MsgTypeLeaveQueue {
			return
		}
	}
}

// startKeepAlive pings conn until the returned stop function is called.
func startKeepAlive(conn *websocket.Conn) (stop func()) {
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				// WriteControl may run alongside the JSON writes in Player.Send.
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}

func (m *Matchmaker) finishConn(player *Player, conn *websocket.Conn) {
	player.connMu.Lock()
	replaced := player.Conn != conn
	if !replaced {
		player.closed.Store(true)
	}
	match := player.match.Load()
	player.connMu.Unlock()

	if !replaced && match == nil && player.tryLeave() {
		m.RemovePlayer(player)
	}
	_ = conn.Close()
	if replaced || match == nil {
		return
	}
	match.send(GameEvent{Type: EventDisconnect, PlayerID: player.ID, Conn: conn})
}

func (m *Matchmaker) startMatch(player1, player2 *Player) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()

	puzzle, mainItems, backpackItems, hero, err := m.loadMatchContent(ctx, player1, player2)
	if err != nil {
		log.Printf("Error preparing match for players %d and %d: %v", player1.ID, player2.ID, err)
		m.returnToQueue([]*Player{player1, player2}, requeueMessage)
		return
	}

	dbMatch := &models.MultiplayerMatch{
		Player1ID: player1.ID,
		Player2ID: player2.ID,
		PuzzleID:  puzzle.ID,
		Status:    models.StatusPlaying,
	}
	if err := m.repo.CreateMultiplayerMatch(ctx, dbMatch); err != nil {
		log.Printf("Error creating multiplayer match: %v", err)
		m.returnToQueue([]*Player{player1, player2}, requeueMessage)
		return
	}

	match := NewMatch(dbMatch, []*Player{player1, player2}, puzzle, mainItems, backpackItems, hero.Type, m.handleMatchEnd)
	if !player1.attachMatch(match) || !player2.attachMatch(match) {
		player1.detachMatch(match)
		player2.detachMatch(match)
		// Release anyone already blocked sending to this never-started match.
		match.cancel()
		m.abortCreatedMatch(dbMatch, player1, player2)
		return
	}
	m.mu.Lock()
	m.activeMatches[player1.ID] = match
	m.activeMatches[player2.ID] = match
	m.mu.Unlock()

	m.notifyPlayer(player1, MsgTypeMatchFound, map[string]interface{}{
		"match_id":      dbMatch.ID,
		"my_name":       player1.Name,
		"opponent_name": player2.Name,
	})
	m.notifyPlayer(player2, MsgTypeMatchFound, map[string]interface{}{
		"match_id":      dbMatch.ID,
		"my_name":       player2.Name,
		"opponent_name": player1.Name,
	})
	log.Printf("Player %d matched with player %d", player1.ID, player2.ID)
	match.StartGame()
}

func (m *Matchmaker) loadMatchContent(ctx context.Context, player1, player2 *Player) (*models.Puzzle, []models.Item, []models.Item, *models.Hero, error) {
	puzzle, err := m.repo.FindUnplayedMutualPuzzle(ctx, player1.ID, player2.ID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	mainItems, err := m.repo.GetItemsByIDs(ctx, puzzle.ItemIDs)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	backpackItems, err := m.repo.GetItemsByIDs(ctx, puzzle.BackPackIDs)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	hero, err := m.repo.GetHeroByID(ctx, puzzle.HeroID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return puzzle, mainItems, backpackItems, hero, nil
}

func (m *Matchmaker) abortCreatedMatch(dbMatch *models.MultiplayerMatch, players ...*Player) {
	dbMatch.Status = models.StatusAborted
	dbMatch.WinnerID = 0
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := m.repo.FinishMultiplayerMatch(ctx, dbMatch); err != nil {
		log.Printf("Error aborting multiplayer match %d: %v", dbMatch.ID, err)
	}
	m.returnToQueue(players, requeueMessage)
}

// returnToQueue puts each live player back on the queue without pairing them
// with each other. Pairing the same two players again would retry a failed
// setup in a loop. A later join pairs with whoever is still waiting.
func (m *Matchmaker) returnToQueue(players []*Player, message string) {
	for _, player := range players {
		if player == nil || player.currentConn() == nil || player.closed.Load() {
			continue
		}
		player.queueState.Store(queueReady)
		player.match.Store(nil)

		m.mu.Lock()
		duplicate := false
		for _, waiting := range m.waiting {
			if waiting.ID == player.ID {
				duplicate = true
				break
			}
		}
		if !duplicate {
			m.waiting = append(m.waiting, player)
		}
		m.mu.Unlock()

		if duplicate {
			// The user already queued again from another tab while this
			// connection was being matched; keep only the newer one.
			_ = player.Conn.Close()
			continue
		}
		m.notifyPlayer(player, MsgTypeWaitingForMatch, message)
	}
}

func (m *Matchmaker) notifyPlayer(player *Player, msgType MessageType, payload interface{}) {
	if player == nil {
		return
	}
	if err := player.Send(ServerMessage{Type: msgType, Payload: payload}); err != nil {
		log.Printf("notify player %d: %v", player.ID, err)
	}
}

// handleMatchEnd runs on the match's event loop when a duel is over.
func (m *Matchmaker) handleMatchEnd(finished *models.MultiplayerMatch) {
	m.mu.Lock()
	for _, playerID := range []uint{finished.Player1ID, finished.Player2ID} {
		if match, ok := m.activeMatches[playerID]; ok && match.DBMatch == finished {
			delete(m.activeMatches, playerID)
		}
	}
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := m.repo.FinishMultiplayerMatch(ctx, finished); err != nil {
		log.Printf("Error saving multiplayer match %d: %v", finished.ID, err)
	}
}

// AbortActiveMatches ends every running duel, e.g. on shutdown.
func (m *Matchmaker) AbortActiveMatches() {
	m.mu.Lock()
	seen := make(map[*Match]struct{}, len(m.activeMatches))
	matches := make([]*Match, 0, len(m.activeMatches))
	for _, match := range m.activeMatches {
		if _, ok := seen[match]; ok {
			continue
		}
		seen[match] = struct{}{}
		matches = append(matches, match)
	}
	m.mu.Unlock()
	for _, match := range matches {
		match.Abort()
	}
}
