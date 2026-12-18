package multiplayer_handlers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"

	"doproj/internal/auth"
	"doproj/internal/httputil"
	"doproj/internal/middleware"
	"doproj/internal/services/multiplayer"

	"github.com/gorilla/websocket"
)

// maxClientMessageBytes caps incoming frames; clients only send tiny JSON.
const maxClientMessageBytes = 4096

type TicketStore interface {
	GenerateTicket(ctx context.Context, userID uint) (string, error)
	ConsumeTicket(ctx context.Context, ticket string) (uint, error)
}

type Matchmaker interface {
	AddPlayer(player *multiplayer.Player)
	GetUserNameByID(ctx context.Context, userID uint) (string, error)
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// Only allow same-origin browser pages (and non-browser clients that send
	// no Origin) so another site cannot open a socket with a stolen ticket.
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		parsed, err := url.Parse(origin)
		if err != nil {
			return false
		}
		return strings.EqualFold(parsed.Host, r.Host)
	},
}

type WebSocketHandler struct {
	ticketStore TicketStore
	matchmaker  Matchmaker
}

func NewWebSocketHandler(ts TicketStore, mm Matchmaker) *WebSocketHandler {
	return &WebSocketHandler{
		ticketStore: ts,
		matchmaker:  mm,
	}
}

// HandleConnections upgrades a request carrying a valid one-time ticket and
// hands the socket to the matchmaker.
func (h *WebSocketHandler) HandleConnections(w http.ResponseWriter, r *http.Request) {
	ticketString := r.URL.Query().Get("ticket")
	if ticketString == "" {
		http.Error(w, "Missing ticket parameter", http.StatusBadRequest)
		return
	}
	userID, err := h.ticketStore.ConsumeTicket(r.Context(), ticketString)
	if err != nil {
		if errors.Is(err, auth.ErrTicketStore) {
			http.Error(w, "ticket store unavailable", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "Invalid or expired ticket", http.StatusUnauthorized)
		return
	}
	// Look the user up before upgrading so a failure is still a normal HTTP error.
	name, err := h.matchmaker.GetUserNameByID(r.Context(), userID)
	if err != nil {
		log.Printf("websocket: load user %d: %v", userID, err)
		http.Error(w, "Could not load user", http.StatusInternalServerError)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade has already written the HTTP error response.
		return
	}
	conn.SetReadLimit(maxClientMessageBytes)

	player := &multiplayer.Player{
		ID:   userID,
		Name: name,
		Conn: conn,
	}
	h.matchmaker.AddPlayer(player)
}

// IssueTicket gives an authenticated user a short-lived WebSocket ticket.
func (h *WebSocketHandler) IssueTicket(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	ticket, err := h.ticketStore.GenerateTicket(r.Context(), userID)
	if err != nil {
		log.Printf("issue ticket for user %d: %v", userID, err)
		http.Error(w, "Failed to generate ticket", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"ticket": ticket})
}
