package scraper

import (
	"doproj/internal/models"
	"testing"
)

func TestExtractValidMatchesKeepsLongTurboGames(t *testing.T) {
	matches := []models.PublicMatch{
		{MatchID: 1, GameMode: gameModeTurbo, Duration: minimumTurboGameDurationSeconds},
		{MatchID: 2, GameMode: gameModeTurbo, Duration: minimumTurboGameDurationSeconds - 1},
		{MatchID: 3, GameMode: 1, Duration: minimumTurboGameDurationSeconds * 2},
		{MatchID: 4, GameMode: gameModeTurbo, Duration: minimumTurboGameDurationSeconds + 10},
		{MatchID: 1, GameMode: gameModeTurbo, Duration: minimumTurboGameDurationSeconds + 10},
	}
	got := extractValidMatches(matches, map[uint64]bool{1: true})
	if len(got) != 1 || got[0].MatchID != 4 {
		t.Fatalf("valid matches = %+v", got)
	}
}
