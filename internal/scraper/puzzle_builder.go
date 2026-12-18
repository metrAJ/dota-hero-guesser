package scraper

import (
	"doproj/internal/models"

	"github.com/lib/pq"
)

const (
	gameModeTurbo                   = 23
	minimumTurboGameDurationSeconds = 30 * 60 // 30m
	requiredMainItems               = 6
	// Player slots 0-127 are Radiant, 128-255 are Dire.
	direSlotStart = 128
)

// extractValidMatches keeps long Turbo games that have not been processed yet.
func extractValidMatches(gatheredMatches []models.PublicMatch, processedMatches map[uint64]bool) []models.PublicMatch {
	validMatches := make([]models.PublicMatch, 0, len(gatheredMatches)/2)
	for _, m := range gatheredMatches {
		if processedMatches[m.MatchID] {
			continue
		}
		if m.GameMode != gameModeTurbo || m.Duration < minimumTurboGameDurationSeconds {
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
