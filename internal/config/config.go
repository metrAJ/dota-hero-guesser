package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const (
	defaultServerPort = "8080"
	defaultDBPort     = "5432"
	minJWTSecretLen   = 32

	defaultScraperInterval    = 30 * time.Minute
	minScraperInterval        = time.Minute
	defaultScraperGamesPerRun = 20
)

type Config struct {
	DBHost            string
	DBPort            string
	DBUser            string
	DBPassword        string
	DBName            string
	DBSSLMode         string
	DBTimeZone        string
	JWTSecret         string
	JWTExpirationTime int // hours
	RedisHost         string
	RedisPassword     string
	ServerPort        string

	// Background OpenDota sync: runs at server start, then every ScraperInterval.
	ScraperEnabled     bool
	ScraperInterval    time.Duration
	ScraperGamesPerRun int
}

func LoadConfig() (*Config, error) {
	// A missing .env is normal in containers, where variables come from the environment.
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("config: could not load .env: %v", err)
	}

	hours, err := strconv.Atoi(getEnv("TOKEN_EXPIRATION_HOURS", ""))
	if err != nil {
		return nil, fmt.Errorf("config: TOKEN_EXPIRATION_HOURS: %w", err)
	}

	cfg := &Config{
		ServerPort:        getEnv("SERVER_PORT", defaultServerPort),
		DBHost:            getEnv("DB_HOST", ""),
		DBPort:            getEnv("DB_PORT", defaultDBPort),
		DBUser:            getEnv("DB_USER", ""),
		DBPassword:        getEnv("DB_PASSWORD", ""),
		DBName:            getEnv("DB_NAME", ""),
		DBSSLMode:         getEnv("DB_SSLMODE", ""),
		DBTimeZone:        getEnv("DB_TIMEZONE", ""),
		JWTSecret:         os.Getenv("JWT_SECRET"),
		JWTExpirationTime: hours,
		RedisHost:         getEnv("REDIS_ADDR", ""),
		RedisPassword:     os.Getenv("REDIS_PASSWORD"),
	}
	if err := cfg.loadScraperConfig(); err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) loadScraperConfig() error {
	var err error
	if c.ScraperEnabled, err = strconv.ParseBool(getEnv("SCRAPER_ENABLED", "true")); err != nil {
		return fmt.Errorf("config: SCRAPER_ENABLED: %w", err)
	}
	if c.ScraperInterval, err = time.ParseDuration(getEnv("SCRAPER_INTERVAL", defaultScraperInterval.String())); err != nil {
		return fmt.Errorf("config: SCRAPER_INTERVAL: %w", err)
	}
	if c.ScraperGamesPerRun, err = strconv.Atoi(getEnv("SCRAPER_GAMES_PER_RUN", strconv.Itoa(defaultScraperGamesPerRun))); err != nil {
		return fmt.Errorf("config: SCRAPER_GAMES_PER_RUN: %w", err)
	}
	return nil
}

// getEnv returns the trimmed value of key, or fallback when it is unset or blank.
func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func (c *Config) validate() error {
	if len(c.JWTSecret) < minJWTSecretLen {
		return fmt.Errorf("config: JWT_SECRET must be at least %d bytes", minJWTSecretLen)
	}
	if c.JWTExpirationTime <= 0 {
		return errors.New("config: TOKEN_EXPIRATION_HOURS must be a positive number")
	}
	if c.DBHost == "" || c.DBUser == "" || c.DBPassword == "" || c.DBName == "" {
		return errors.New("config: DB_HOST, DB_USER, DB_PASSWORD, and DB_NAME are required")
	}
	if c.RedisHost == "" {
		return errors.New("config: REDIS_ADDR is required")
	}
	if _, err := strconv.ParseUint(c.ServerPort, 10, 16); err != nil {
		return fmt.Errorf("config: SERVER_PORT %q is not a valid port", c.ServerPort)
	}
	if c.ScraperEnabled {
		if c.ScraperInterval < minScraperInterval {
			return fmt.Errorf("config: SCRAPER_INTERVAL must be at least %s", minScraperInterval)
		}
		if c.ScraperGamesPerRun < 0 {
			return errors.New("config: SCRAPER_GAMES_PER_RUN cannot be negative")
		}
	}
	return nil
}
