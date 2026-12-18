package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"doproj/internal/auth"
	"doproj/internal/config"
)

func TestAuthenticate(t *testing.T) {
	tm := auth.NewTokenManager(&config.Config{JWTSecret: "0123456789abcdef0123456789abcdef", JWTExpirationTime: 1})
	token, err := tm.GenerateToken(42)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewAuthMiddleware(tm).Authenticate(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := UserIDFromContext(r.Context()); !ok || id != 42 {
			t.Errorf("user id = %d, %v", id, ok)
		}
	})

	tests := []struct {
		header string
		want   int
	}{
		{"Bearer " + token, http.StatusOK},
		{"bearer " + token, http.StatusOK},
		{"", http.StatusUnauthorized},
		{"Bearer", http.StatusUnauthorized},
		{"Basic " + token, http.StatusUnauthorized},
		{"Bearer " + token + "x", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if tt.header != "" {
			req.Header.Set("Authorization", tt.header)
		}
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != tt.want {
			t.Errorf("header %q: status %d, want %d", tt.header, rec.Code, tt.want)
		}
	}
}
