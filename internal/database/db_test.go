package database

import (
	"testing"

	"doproj/internal/config"
)

func TestBuildDSNQuotesValues(t *testing.T) {
	cfg := &config.Config{
		DBHost:     "localhost",
		DBPort:     "5432",
		DBUser:     "user",
		DBPassword: `p@ss word'\x`,
		DBName:     "doproj",
	}
	want := `host=localhost port=5432 user=user password='p@ss word\'\\x' dbname=doproj`
	if got := buildDSN(cfg); got != want {
		t.Fatalf("buildDSN() =\n%s\nwant\n%s", got, want)
	}

	cfg.DBSSLMode = "disable"
	cfg.DBTimeZone = "Europe/Kyiv"
	if got := buildDSN(cfg); got != want+` sslmode=disable TimeZone=Europe/Kyiv` {
		t.Fatalf("buildDSN() with options = %s", got)
	}
}
