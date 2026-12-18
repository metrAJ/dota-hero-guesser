package config

import (
	"strings"
	"testing"
	"time"
)

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TOKEN_EXPIRATION_HOURS", "24")
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("DB_HOST", "localhost")
	t.Setenv("DB_USER", "user")
	t.Setenv("DB_PASSWORD", "password")
	t.Setenv("DB_NAME", "doproj")
	t.Setenv("REDIS_ADDR", "localhost:6379")
}

func TestLoadConfigRejectsShortSecret(t *testing.T) {
	setValidEnv(t)
	t.Setenv("JWT_SECRET", "too-short")
	_, err := LoadConfig()
	if err == nil || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Fatalf("LoadConfig() error = %v", err)
	}
}

func TestLoadConfigRequiresRedis(t *testing.T) {
	setValidEnv(t)
	t.Setenv("REDIS_ADDR", "")
	_, err := LoadConfig()
	if err == nil || !strings.Contains(err.Error(), "REDIS_ADDR") {
		t.Fatalf("LoadConfig() error = %v", err)
	}
}

func TestLoadConfigRequiresDatabase(t *testing.T) {
	setValidEnv(t)
	t.Setenv("DB_NAME", "")
	_, err := LoadConfig()
	if err == nil || !strings.Contains(err.Error(), "DB_NAME") {
		t.Fatalf("LoadConfig() error = %v", err)
	}
}

func TestLoadConfigRejectsBadExpiration(t *testing.T) {
	setValidEnv(t)
	t.Setenv("TOKEN_EXPIRATION_HOURS", "nope")
	_, err := LoadConfig()
	if err == nil || !strings.Contains(err.Error(), "TOKEN_EXPIRATION_HOURS") {
		t.Fatalf("LoadConfig() error = %v", err)
	}
}

func TestLoadConfigAcceptsCompleteEnv(t *testing.T) {
	setValidEnv(t)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.JWTExpirationTime != 24 || cfg.RedisHost != "localhost:6379" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadConfigRejectsNonPositiveExpiration(t *testing.T) {
	setValidEnv(t)
	t.Setenv("TOKEN_EXPIRATION_HOURS", "0")
	_, err := LoadConfig()
	if err == nil || !strings.Contains(err.Error(), "TOKEN_EXPIRATION_HOURS") {
		t.Fatalf("LoadConfig() error = %v", err)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	setValidEnv(t)
	t.Setenv("SERVER_PORT", "")
	t.Setenv("DB_PORT", "")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.ServerPort != defaultServerPort || cfg.DBPort != defaultDBPort {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
}

func TestLoadConfigScraperDefaults(t *testing.T) {
	setValidEnv(t)
	t.Setenv("SCRAPER_ENABLED", "")
	t.Setenv("SCRAPER_INTERVAL", "")
	t.Setenv("SCRAPER_GAMES_PER_RUN", "")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if !cfg.ScraperEnabled || cfg.ScraperInterval != 30*time.Minute || cfg.ScraperGamesPerRun != defaultScraperGamesPerRun {
		t.Fatalf("unexpected scraper config: %+v", cfg)
	}
}

func TestLoadConfigScraperValidation(t *testing.T) {
	for key, value := range map[string]string{
		"SCRAPER_ENABLED":       "maybe",
		"SCRAPER_INTERVAL":      "10s",
		"SCRAPER_GAMES_PER_RUN": "-1",
	} {
		t.Run(key, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(key, value)
			if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("LoadConfig() error = %v, want it to mention %s", err, key)
			}
		})
	}
}

func TestLoadConfigScraperDisabledSkipsValidation(t *testing.T) {
	setValidEnv(t)
	t.Setenv("SCRAPER_ENABLED", "false")
	t.Setenv("SCRAPER_INTERVAL", "10s")
	if _, err := LoadConfig(); err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
}
