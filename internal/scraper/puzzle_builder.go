package scraper

import (
	"doproj/internal/models"

	"github.com/lib/pq"
)

// OpenDota game_mode and lobby_type values.
const (
	gameModeAllPick       = 1
	gameModeRankedAllPick = 22
	gameModeTurbo         = 23

	lobbyTypeMatchmaking = 0
	lobbyTypeRanked      = 7
)

const (
	requiredMainItems = 6
	// Player slots 0-127 are Radiant, 128-255 are Dire.
	direSlotStart = 128
)

// minimumDurationSeconds lists the game modes puzzles come from and how long a
// match must last before players usually have six finished items. Turbo gets
// there faster than normal games.
var minimumDurationSeconds = map[int]int{
	gameModeAllPick:       35 * 60,
	gameModeRankedAllPick: 35 * 60,
	gameModeTurbo:         30 * 60,
}

// extractValidMatches keeps long enough All Pick, Ranked All Pick and Turbo
// games from normal or ranked matchmaking that have not been processed yet.
// Custom lobbies, bot games and event modes are skipped.
func extractValidMatches(gatheredMatches []models.PublicMatch, processedMatches map[uint64]bool) []models.PublicMatch {
	validMatches := make([]models.PublicMatch, 0, len(gatheredMatches)/2)
	for _, m := range gatheredMatches {
		if processedMatches[m.MatchID] {
			continue
		}
		if m.LobbyType != lobbyTypeMatchmaking && m.LobbyType != lobbyTypeRanked {
			continue
		}
		minDuration, ok := minimumDurationSeconds[m.GameMode]
		if !ok || m.Duration < minDuration {
			continue
		}
		validMatches = append(validMatches, m)
	}
	return validMatches
}

// extractPuzzles builds one puzzle per player who finished with a full
// inventory of six main items.
func extractPuzzles(match *models.MatchDetailsResponse) []models.Puzzle {
	var validPuzzles []models.Puzzle
	for _, p := range match.Players {
		if p.HeroID == 0 {
			continue
		}
		mainItemIDs := nonZero(p.Item0, p.Item1, p.Item2, p.Item3, p.Item4, p.Item5)
		if len(mainItemIDs) < requiredMainItems {
			continue
		}
		backpackItemIDs := nonZero(p.BackPack0, p.BackPack1, p.BackPack2)

		isRadiant := p.PlayerSlot < direSlotStart
		validPuzzles = append(validPuzzles, models.Puzzle{
			MatchID:     match.MatchID,
			HeroID:      p.HeroID,
			ItemIDs:     pq.Int64Array(mainItemIDs),
			BackPackIDs: pq.Int64Array(backpackItemIDs),
			IsWon:       isRadiant == match.RadiantWin,
		})
	}
	return validPuzzles
}

func nonZero(ids ...int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != 0 {
			out = append(out, id)
		}
	}
	return out
}
