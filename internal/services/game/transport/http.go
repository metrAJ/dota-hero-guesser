package game_handlers

import (
	"context"
	"errors"
	"log"
	"net/http"

	"doproj/internal/httputil"
	"doproj/internal/middleware"
	"doproj/internal/models"
	"doproj/internal/services/game"
)

type GameService interface {
	GetAllHeroes(ctx context.Context) ([]models.Hero, error)
	GetGameView(ctx context.Context, userID uint) (*models.GameStateResponse, error)
	ProcessGuess(ctx context.Context, userID, roundID, guessID uint) (*models.GameStateResponse, error)
}

type GameHandler struct {
	service GameService
}

func NewGameHandler(service GameService) *GameHandler {
	return &GameHandler{service: service}
}

// GetRound returns the authenticated user's current solo round.
func (h *GameHandler) GetRound(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	response, err := h.service.GetGameView(r.Context(), userID)
	if err != nil {
		if errors.Is(err, game.ErrNoPuzzles) {
			http.Error(w, "No puzzles left. Check back later!", http.StatusNotFound)
			return
		}
		log.Printf("get round for user %d: %v", userID, err)
		http.Error(w, "Could not load round", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, response)
}

// MakeGuess submits a hero guess for the given round.
func (h *GameHandler) MakeGuess(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	var input struct {
		RoundID uint `json:"round_id"`
		GuessID uint `json:"guess_id"`
	}
	if err := httputil.DecodeJSON(w, r, &input); err != nil || input.RoundID == 0 || input.GuessID == 0 {
		http.Error(w, "Invalid input", http.StatusBadRequest)
		return
	}
	response, err := h.service.ProcessGuess(r.Context(), userID, input.RoundID, input.GuessID)
	if err != nil {
		if errors.Is(err, game.ErrInvalidRound) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		log.Printf("guess for user %d round %d: %v", userID, input.RoundID, err)
		http.Error(w, "Could not submit guess", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, response)
}

// GetHeroes lists every hero for the guess picker.
func (h *GameHandler) GetHeroes(w http.ResponseWriter, r *http.Request) {
	heroes, err := h.service.GetAllHeroes(r.Context())
	if err != nil {
		log.Printf("get heroes: %v", err)
		http.Error(w, "Could not fetch heroes", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, heroes)
}
