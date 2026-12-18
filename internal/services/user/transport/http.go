package user_handlers

import (
	"context"
	"errors"
	"log"
	"net/http"

	"doproj/internal/httputil"
	"doproj/internal/middleware"
	"doproj/internal/models"
	"doproj/internal/services/user"

	"gorm.io/gorm"
)

type UserService interface {
	CreateUser(ctx context.Context, user *models.User) error
	LoginUser(ctx context.Context, username, password string) (string, error)
	GetTopPlayers(ctx context.Context) ([]models.User, error)
	GetUserByID(ctx context.Context, userID uint) (*models.User, error)
}

type UserHandler struct {
	service UserService
}

func NewUserHandler(service UserService) *UserHandler {
	return &UserHandler{service: service}
}

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type leaderboardEntry struct {
	Username string `json:"username"`
	Wins     int    `json:"wins"`
}

func (h *UserHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := httputil.DecodeJSON(w, r, &req); err != nil {
		http.Error(w, "Invalid request payload", http.StatusBadRequest)
		return
	}
	newUser := &models.User{
		Username: req.Username,
		Password: req.Password,
	}
	if err := h.service.CreateUser(r.Context(), newUser); err != nil {
		var validationErr *user.ValidationError
		switch {
		case errors.As(err, &validationErr):
			http.Error(w, validationErr.Error(), http.StatusBadRequest)
		case errors.Is(err, user.ErrUsernameTaken):
			http.Error(w, "Username already taken", http.StatusConflict)
		default:
			log.Printf("register: %v", err)
			http.Error(w, "Could not create user", http.StatusInternalServerError)
		}
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]string{"message": "User created successfully. Now log in."})
}

func (h *UserHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := httputil.DecodeJSON(w, r, &req); err != nil {
		http.Error(w, "Invalid request payload", http.StatusBadRequest)
		return
	}
	token, err := h.service.LoginUser(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, user.ErrInvalidCredentials) {
			http.Error(w, "Invalid username or password", http.StatusUnauthorized)
			return
		}
		log.Printf("login: %v", err)
		http.Error(w, "Could not log in", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (h *UserHandler) GetTopPlayers(w http.ResponseWriter, r *http.Request) {
	users, err := h.service.GetTopPlayers(r.Context())
	if err != nil {
		log.Printf("top players: %v", err)
		http.Error(w, "Could not fetch top players", http.StatusInternalServerError)
		return
	}
	entries := make([]leaderboardEntry, 0, len(users))
	for _, u := range users {
		entries = append(entries, leaderboardEntry{Username: u.Username, Wins: u.Wins})
	}
	httputil.WriteJSON(w, http.StatusOK, entries)
}

func (h *UserHandler) GetUserStats(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	u, err := h.service.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// The token is valid but its user no longer exists.
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("stats for user %d: %v", userID, err)
		http.Error(w, "Could not fetch user stats", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, models.UserStatsResponse{
		Name:   u.Username,
		Wins:   u.Wins,
		Losses: u.Losses,
	})
}
