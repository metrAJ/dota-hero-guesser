package multiplayer

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"doproj/internal/models"

	"github.com/gorilla/websocket"
)

// Duel timing and hint schedule.
const (
	phaseDuration   = 30 * time.Second
	phaseGap        = time.Second
	reconnectGrace  = 30 * time.Second
	maxPhases       = 20
	backpackPhase   = 4
	outcomePhase    = 5
	attributePhase  = 6
	writeTimeout    = 5 * time.Second
	eventLoopBuffer = 0 // unbuffered: an accepted event is always processed
)

type EventType string

const (
	EventGuess        EventType = "guess"
	EventTimeout      EventType = "timeout"
	EventDisconnect   EventType = "disconnect"
	EventNextPhase    EventType = "next_phase"
	EventReconnect    EventType = "reconnect"
	EventGraceExpired EventType = "grace_expired"
	EventAbort        EventType = "abort"
)

const (
	queueReady   int32 = 0
	queueClaimed int32 = 1
	queueLeft    int32 = 2
)

type GameEvent struct {
	Type     EventType
	PlayerID uint
	HeroID   uint
	Phase    uint
	Seq      uint64
	Conn     *websocket.Conn
	Reply    chan bool
}

type OnGameEndCallback func(updatedMatch *models.MultiplayerMatch)

// Match is one duel. All of its state is owned by the goroutine running
// runEventLoop; other goroutines talk to it only through events.
type Match struct {
	DBMatch       *models.MultiplayerMatch
	Puzzle        *models.Puzzle
	MainItems     []models.Item
	BackpackItems []models.Item
	heroAttribute string
	saveResult    OnGameEndCallback
	over          atomic.Bool

	Players        map[uint]*Player
	WrongGuesses   map[string][]uint
	CurrentGuesses map[uint]Guess

	CurrentPhase  uint
	phaseOpen     bool
	phaseDeadline time.Time
	phaseTimer    *time.Timer
	// disconnectSeq tells a grace timer apart from the timer of an earlier
	// disconnect that was followed by a reconnect.
	disconnectSeq map[uint]uint64

	events chan GameEvent
	sounds *soundBag

	ctx    context.Context
	cancel context.CancelFunc
}

type Player struct {
	ID   uint
	Name string
	Conn *websocket.Conn

	writeMu    sync.Mutex
	connMu     sync.Mutex
	queueState atomic.Int32
	closed     atomic.Bool
	match      atomic.Pointer[Match]
}

type Guess struct {
	HeroID    uint
	Timestamp time.Time
}

func (p *Player) attachMatch(match *Match) bool {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	if p.closed.Load() {
		return false
	}
	p.match.Store(match)
	return true
}

func (p *Player) detachMatch(match *Match) {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	if p.match.Load() == match {
		p.match.Store(nil)
		if p.queueState.Load() == queueClaimed {
			p.queueState.Store(queueReady)
		}
	}
}

func (p *Player) tryClaim() bool {
	return p.queueState.CompareAndSwap(queueReady, queueClaimed)
}

func (p *Player) tryLeave() bool {
	return p.queueState.CompareAndSwap(queueReady, queueLeft)
}

func (p *Player) currentConn() *websocket.Conn {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	return p.Conn
}

func (p *Player) Send(msg ServerMessage) error {
	if p == nil {
		return errors.New("nil player")
	}
	conn := p.currentConn()
	if conn == nil {
		return errors.New("no connection")
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	return conn.WriteJSON(msg)
}

func NewMatch(dbm *models.MultiplayerMatch, players []*Player, puzzle *models.Puzzle, mainItems, backpackItems []models.Item, heroAttribute string, saveResult OnGameEndCallback) *Match {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Match{
		DBMatch:        dbm,
		Players:        make(map[uint]*Player, len(players)),
		Puzzle:         puzzle,
		MainItems:      mainItems,
		BackpackItems:  backpackItems,
		heroAttribute:  heroAttribute,
		saveResult:     saveResult,
		WrongGuesses:   make(map[string][]uint, len(players)),
		CurrentGuesses: make(map[uint]Guess),
		disconnectSeq:  make(map[uint]uint64, len(players)),
		events:         make(chan GameEvent, eventLoopBuffer),
		sounds:         newSoundBag(),
		ctx:            ctx,
		cancel:         cancel,
	}
	for _, p := range players {
		m.Players[p.ID] = p
		m.WrongGuesses[p.Name] = []uint{}
	}
	return m
}

func (m *Match) IsOver() bool {
	return m.over.Load()
}

func (m *Match) StartGame() {
	go m.runEventLoop()
}

// send delivers an event to the loop, or reports false once the match is gone.
func (m *Match) send(event GameEvent) bool {
	select {
	case m.events <- event:
		return true
	case <-m.ctx.Done():
		return false
	}
}

// sendAfter delivers an event after d without blocking the caller.
func (m *Match) sendAfter(d time.Duration, event GameEvent) *time.Timer {
	return time.AfterFunc(d, func() { m.send(event) })
}

// RequestReconnect hands conn to the match as player p's new connection. It
// returns false if the match is over, in which case conn is left untouched
// and the caller can queue the player instead. When it returns true, the
// match has already switched to conn, so any later disconnect is seen after it.
func (m *Match) RequestReconnect(p *Player) bool {
	if p == nil || p.Conn == nil {
		return false
	}
	reply := make(chan bool, 1)
	if !m.send(GameEvent{Type: EventReconnect, PlayerID: p.ID, Conn: p.Conn, Reply: reply}) {
		return false
	}
	return <-reply
}

func (m *Match) Abort() {
	m.send(GameEvent{Type: EventAbort})
}

func (m *Match) runEventLoop() {
	m.startPhase()
	for {
		select {
		case <-m.ctx.Done():
			return
		case event := <-m.events:
			m.handleEvent(event)
		}
	}
}

func (m *Match) handleEvent(event GameEvent) {
	if event.Type == EventReconnect {
		// Always answer, even when the match is over, so the caller never hangs.
		accepted := m.handleReconnect(event.PlayerID, event.Conn)
		if event.Reply != nil {
			event.Reply <- accepted
		}
		return
	}
	if m.over.Load() {
		return
	}
	switch event.Type {
	case EventGuess:
		m.handleGuess(event.PlayerID, event.HeroID)
	case EventTimeout:
		if event.Phase == m.CurrentPhase && m.phaseOpen {
			m.resolvePhase()
		}
	case EventNextPhase:
		m.startPhase()
	case EventDisconnect:
		m.handleDisconnect(event.PlayerID, event.Conn)
	case EventGraceExpired:
		m.handleGraceExpired(event.PlayerID, event.Seq)
	case EventAbort:
		m.finish(models.StatusAborted, 0, map[string]interface{}{
			"reason":  "aborted",
			"hero_id": m.Puzzle.HeroID,
		})
	}
}

func (m *Match) phaseInfo() map[string]interface{} {
	timeLeft := int(time.Until(m.phaseDeadline).Round(time.Second) / time.Second)
	if timeLeft < 0 || !m.phaseOpen {
		timeLeft = 0
	}
	hints := map[string]interface{}{
		"round":      m.CurrentPhase,
		"time_limit": timeLeft,
		"main_items": m.MainItems,
	}
	if m.CurrentPhase >= backpackPhase {
		hints["backpack_items"] = m.BackpackItems
	}
	if m.CurrentPhase >= outcomePhase {
		hints["is_won"] = m.Puzzle.IsWon
	}
	if m.CurrentPhase >= attributePhase {
		hints["hero_attribute"] = m.heroAttribute
	}
	return hints
}

func (m *Match) startPhase() {
	if m.over.Load() {
		return
	}
	m.CurrentPhase++
	m.phaseOpen = true
	m.phaseDeadline = time.Now().Add(phaseDuration)
	m.CurrentGuesses = make(map[uint]Guess)

	m.broadcast(MsgTypePhaseStart, m.phaseInfo())
	m.phaseTimer = m.sendAfter(phaseDuration, GameEvent{Type: EventTimeout, Phase: m.CurrentPhase})
}

func (m *Match) resolvePhase() {
	if m.over.Load() || !m.phaseOpen {
		return
	}
	m.phaseOpen = false
	m.stopTimer()

	correctPlayers, resultsPayload := m.gradeGuesses()
	// A round with a miss gets one shared clip. A winning round doesn't:
	// the game-over sound follows right after.
	if len(correctPlayers) == 0 && len(m.CurrentGuesses) > 0 {
		resultsPayload["sound"] = m.sounds.pick(&roundMissSounds)
	}
	m.broadcast(MsgTypePhaseResults, resultsPayload)

	if winnerID, ok := m.determinePhaseWinner(correctPlayers); ok {
		m.endGame(winnerID, "guessed_hero")
		return
	}
	if m.CurrentPhase >= maxPhases {
		m.endGameDraw()
		return
	}
	m.sendAfter(phaseGap, GameEvent{Type: EventNextPhase})
}

func (m *Match) gradeGuesses() ([]uint, map[string]interface{}) {
	var correctPlayers []uint
	guessesPayload := make(map[uint]uint, len(m.CurrentGuesses))

	for playerID, guess := range m.CurrentGuesses {
		guessesPayload[playerID] = guess.HeroID
		if guess.HeroID == m.Puzzle.HeroID {
			correctPlayers = append(correctPlayers, playerID)
			continue
		}
		if player := m.Players[playerID]; player != nil {
			m.WrongGuesses[player.Name] = append(m.WrongGuesses[player.Name], guess.HeroID)
		}
	}
	payload := map[string]interface{}{
		"guesses":       guessesPayload,
		"wrong_guesses": copyWrongGuesses(m.WrongGuesses),
	}
	return correctPlayers, payload
}

func copyWrongGuesses(src map[string][]uint) map[string][]uint {
	dst := make(map[string][]uint, len(src))
	for name, guesses := range src {
		dst[name] = append([]uint(nil), guesses...)
	}
	return dst
}

// determinePhaseWinner picks the correct player who locked in first.
func (m *Match) determinePhaseWinner(correctPlayers []uint) (uint, bool) {
	if len(correctPlayers) == 0 {
		return 0, false
	}
	winner := correctPlayers[0]
	for _, candidate := range correctPlayers[1:] {
		if m.CurrentGuesses[candidate].Timestamp.Before(m.CurrentGuesses[winner].Timestamp) {
			winner = candidate
		}
	}
	return winner, true
}

func (m *Match) endGame(winnerID uint, reason string) {
	winnerName := ""
	if player := m.Players[winnerID]; player != nil {
		winnerName = player.Name
	}
	m.finish(models.StatusCompleted, winnerID, map[string]interface{}{
		"winner_name": winnerName,
		"hero_id":     m.Puzzle.HeroID,
		"reason":      reason,
	})
}

func (m *Match) endGameDraw() {
	m.finish(models.StatusDraw, 0, map[string]interface{}{
		"reason":  "draw",
		"hero_id": m.Puzzle.HeroID,
	})
}

// finish ends the match once: it tells the players, saves the result and
// stops the event loop.
func (m *Match) finish(status string, winnerID uint, gameOverPayload map[string]interface{}) {
	if !m.over.CompareAndSwap(false, true) {
		return
	}
	m.phaseOpen = false
	m.stopTimer()
	m.DBMatch.Status = status
	m.DBMatch.WinnerID = winnerID
	switch {
	case status == models.StatusDraw:
		gameOverPayload["sound"] = m.sounds.pick(&drawSounds)
	case status == models.StatusCompleted && winnerID != 0:
		gameOverPayload["sound"] = m.sounds.pick(&duelWinSounds)
	}
	m.broadcast(MsgTypeGameOver, gameOverPayload)
	if m.saveResult != nil {
		m.saveResult(m.DBMatch)
	}
	m.cancel()
}

func (m *Match) stopTimer() {
	if m.phaseTimer != nil {
		m.phaseTimer.Stop()
	}
}

func (m *Match) handleGuess(playerID, heroID uint) {
	player, exists := m.Players[playerID]
	if !exists || !m.phaseOpen || heroID == 0 {
		return
	}
	if _, alreadyGuessed := m.CurrentGuesses[playerID]; alreadyGuessed {
		_ = player.Send(ServerMessage{Type: MsgTypeError, Payload: "Already guessed."})
		return
	}
	m.CurrentGuesses[playerID] = Guess{HeroID: heroID, Timestamp: time.Now()}
	_ = player.Send(ServerMessage{Type: MsgTypeGuessLocked, Payload: "Guess received."})
	if len(m.CurrentGuesses) == len(m.Players) {
		m.resolvePhase()
	}
}

func (m *Match) handleDisconnect(playerID uint, localConn *websocket.Conn) {
	player, exists := m.Players[playerID]
	if !exists {
		return
	}
	player.connMu.Lock()
	if player.Conn == nil || (localConn != nil && player.Conn != localConn) {
		// Already gone, or an old connection closing after a reconnect.
		player.connMu.Unlock()
		return
	}
	player.Conn = nil
	player.connMu.Unlock()

	log.Printf("Player %d lost connection to match %d. %s grace period started.", playerID, m.DBMatch.ID, reconnectGrace)
	m.sendToOthers(playerID, MsgTypeWaiting, "Opponent disconnected. You will win in 30 seconds if they do not return.")

	m.disconnectSeq[playerID]++
	m.sendAfter(reconnectGrace, GameEvent{Type: EventGraceExpired, PlayerID: playerID, Seq: m.disconnectSeq[playerID]})
}

// handleGraceExpired forfeits a player who has not come back since the
// disconnect that started this grace period.
func (m *Match) handleGraceExpired(playerID uint, seq uint64) {
	player, exists := m.Players[playerID]
	if !exists || seq != m.disconnectSeq[playerID] || player.currentConn() != nil {
		return
	}
	log.Printf("Player %d abandoned match %d.", playerID, m.DBMatch.ID)
	delete(m.Players, playerID)

	var survivor *Player
	for _, p := range m.Players {
		if p.currentConn() != nil {
			survivor = p
		}
	}
	if survivor == nil {
		m.endGameDraw()
		return
	}
	m.endGame(survivor.ID, "opponent_disconnected")
}

// handleReconnect swaps in a returning player's new connection and replays
// the current phase. It reports false if the match can no longer be joined.
func (m *Match) handleReconnect(playerID uint, conn *websocket.Conn) bool {
	if conn == nil || m.over.Load() {
		return false
	}
	player, exists := m.Players[playerID]
	if !exists {
		return false
	}

	player.connMu.Lock()
	old := player.Conn
	player.Conn = conn
	player.connMu.Unlock()
	if old != nil && old != conn {
		_ = old.Close()
	}

	opponentName := ""
	for id, other := range m.Players {
		if id != player.ID {
			opponentName = other.Name
		}
	}
	m.sendToOthers(player.ID, MsgTypeWaiting, "Opponent returned. Resuming the match.")

	_ = player.Send(ServerMessage{
		Type: MsgTypeMatchFound,
		Payload: map[string]interface{}{
			"match_id":      m.DBMatch.ID,
			"my_name":       player.Name,
			"opponent_name": opponentName,
		},
	})
	payload := m.phaseInfo()
	payload["wrong_guesses"] = copyWrongGuesses(m.WrongGuesses)
	_ = player.Send(ServerMessage{Type: MsgTypePhaseStart, Payload: payload})
	log.Printf("Player %d reconnected to match %d", player.ID, m.DBMatch.ID)
	return true
}

func (m *Match) sendToOthers(exceptID uint, msgType MessageType, payload interface{}) {
	for id, other := range m.Players {
		if id != exceptID {
			_ = other.Send(ServerMessage{Type: msgType, Payload: payload})
		}
	}
}

func (m *Match) broadcast(msgType MessageType, payload interface{}) {
	msg := ServerMessage{Type: msgType, Payload: payload}
	for _, player := range m.Players {
		if err := player.Send(msg); err != nil {
			log.Printf("broadcast %s to player %d: %v", msgType, player.ID, err)
		}
	}
}
