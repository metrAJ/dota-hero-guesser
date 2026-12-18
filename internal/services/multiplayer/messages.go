package multiplayer

type MessageType string

const (
	MsgTypeGuess           MessageType = "guess"
	MsgTypeGuessLocked     MessageType = "guess_locked"
	MsgTypeLeaveQueue      MessageType = "leave_queue"
	MsgTypeWaiting         MessageType = "waiting"
	MsgTypeWaitingForMatch MessageType = "waiting_for_match"
	MsgTypeMatchFound      MessageType = "match_found"
	MsgTypePhaseStart      MessageType = "phase_start"
	MsgTypePhaseResults    MessageType = "phase_results"
	MsgTypeGuessResult     MessageType = "guess_result"
	MsgTypeGameOver        MessageType = "game_over"
	MsgTypeError           MessageType = "error"
)

type ClientMessage struct {
	Type   MessageType `json:"type"`
	HeroID uint        `json:"hero_id"`
}

type ServerMessage struct {
	Type    MessageType `json:"type"`
	Payload interface{} `json:"payload"`
}
