package scraper

import (
	"doproj/internal/models"
	"testing"
)

func TestExtractValidMatchesFiltersModeLobbyAndDuration(t *testing.T) {
	turbo := minimumDurationSeconds[gameModeTurbo]
	allPick := minimumDurationSeconds[gameModeAllPick]
	matches := []models.PublicMatch{
		{MatchID: 1, GameMode: gameModeTurbo, LobbyType: lobbyTypeMatchmaking, Duration: turbo + 10},     // already processed
		{MatchID: 2, GameMode: gameModeTurbo, LobbyType: lobbyTypeMatchmaking, Duration: turbo},          // keep: Turbo at the limit
		{MatchID: 3, GameMode: gameModeTurbo, LobbyType: lobbyTypeMatchmaking, Duration: turbo - 1},      // too short
		{MatchID: 4, GameMode: gameModeAllPick, LobbyType: lobbyTypeMatchmaking, Duration: allPick},      // keep: All Pick
		{MatchID: 5, GameMode: gameModeAllPick, LobbyType: lobbyTypeMatchmaking, Duration: turbo},        // too short for All Pick
		{MatchID: 6, GameMode: gameModeRankedAllPick, LobbyType: lobbyTypeRanked, Duration: allPick + 1}, // keep: ranked
		{MatchID: 7, GameMode: 19, LobbyType: lobbyTypeMatchmaking, Duration: allPick * 2},               // event mode
		{MatchID: 8, GameMode: gameModeAllPick, LobbyType: 1, Duration: allPick * 2},                     // custom lobby
		{MatchID: 9, GameMode: gameModeTurbo, LobbyType: 4, Duration: turbo * 2},                         // bot game
	}
	got := extractValidMatches(matches, map[uint64]bool{1: true})
	var ids []uint64
	for _, m := range got {
		ids = append(ids, m.MatchID)
	}
	if len(ids) != 3 || ids[0] != 2 || ids[1] != 4 || ids[2] != 6 {
		t.Fatalf("valid match IDs = %v, want [2 4 6]", ids)
	}
}
