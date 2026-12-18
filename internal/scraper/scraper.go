package scraper

import (
	"context"
	"fmt"
	"log"
	"time"

	"doproj/internal/models"
)

// requestDelay keeps the scraper under the OpenDota free tier limit of 60
// requests per minute.
const requestDelay = time.Second

type ScraperRepository interface {
	SaveHeroes(ctx context.Context, heroes []models.Hero) error
	SaveItems(ctx context.Context, items []models.Item) error
	SavePuzzle(ctx context.Context, puzzle *models.Puzzle) error
	GetProcessedMatchIDs(ctx context.Context) (map[uint64]bool, error)
}

type DataProvider interface {
	FetchHeroes(ctx context.Context) ([]models.Hero, error)
	FetchItems(ctx context.Context) ([]models.Item, error)
	FetchPublicMatches(ctx context.Context, lessThan uint64) ([]models.PublicMatch, error)
	FetchMatchDetails(ctx context.Context, matchID uint64) (*models.MatchDetailsResponse, error)
}

type DotaScraper struct {
	repo         ScraperRepository
	dataProvider DataProvider
	delay        time.Duration
}

func NewScraper(repo ScraperRepository, dataProvider DataProvider) *DotaScraper {
	return &DotaScraper{
		repo:         repo,
		dataProvider: dataProvider,
		delay:        requestDelay,
	}
}

func (s *DotaScraper) SeedHeroes(ctx context.Context) error {
	heroes, err := s.dataProvider.FetchHeroes(ctx)
	if err != nil {
		return fmt.Errorf("fetch heroes: %w", err)
	}
	if err := s.repo.SaveHeroes(ctx, uniqueByID(heroes, func(h models.Hero) uint { return h.ID })); err != nil {
		return fmt.Errorf("save heroes: %w", err)
	}
	log.Printf("scraper: %d heroes synced", len(heroes))
	return nil
}

func (s *DotaScraper) SeedItems(ctx context.Context) error {
	items, err := s.dataProvider.FetchItems(ctx)
	if err != nil {
		return fmt.Errorf("fetch items: %w", err)
	}
	if err := s.repo.SaveItems(ctx, uniqueByID(items, func(i models.Item) uint { return i.ID })); err != nil {
		return fmt.Errorf("save items: %w", err)
	}
	log.Printf("scraper: %d items synced", len(items))
	return nil
}

// SeedPuzzles walks the public match list backwards in time and turns up to
// limit new, eligible matches into puzzles.
func (s *DotaScraper) SeedPuzzles(ctx context.Context, limit int) error {
	processedMatches, err := s.repo.GetProcessedMatchIDs(ctx)
	if err != nil {
		return fmt.Errorf("load processed matches: %w", err)
	}
	var lessThan uint64
	processedGames := 0
	savedPuzzles := 0
	for processedGames < limit {
		matches, err := s.dataProvider.FetchPublicMatches(ctx, lessThan)
		if err != nil {
			return fmt.Errorf("fetch public matches: %w", err)
		}
		if len(matches) == 0 {
			break
		}
		oldest := oldestMatchID(matches)
		if lessThan != 0 && oldest >= lessThan {
			// The API did not move backwards; stop instead of looping forever.
			break
		}
		for _, match := range extractValidMatches(matches, processedMatches) {
			if processedGames >= limit {
				break
			}
			if err := s.wait(ctx); err != nil {
				return err
			}
			processedMatches[match.MatchID] = true
			matchDetails, err := s.dataProvider.FetchMatchDetails(ctx, match.MatchID)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				log.Printf("scraper: skip match %d: %v", match.MatchID, err)
				continue
			}
			for _, puzzle := range extractPuzzles(matchDetails) {
				if err := s.repo.SavePuzzle(ctx, &puzzle); err != nil {
					return fmt.Errorf("save puzzle for match %d: %w", match.MatchID, err)
				}
				savedPuzzles++
			}
			processedGames++
		}
		lessThan = oldest
		if err := s.wait(ctx); err != nil {
			return err
		}
	}
	log.Printf("scraper: %d puzzles added from %d matches", savedPuzzles, processedGames)
	return nil
}

// uniqueByID drops later entries that repeat an ID; one upsert statement
// cannot touch the same row twice.
func uniqueByID[T any](rows []T, id func(T) uint) []T {
	seen := make(map[uint]struct{}, len(rows))
	out := rows[:0:0]
	for _, row := range rows {
		if _, dup := seen[id(row)]; dup {
			continue
		}
		seen[id(row)] = struct{}{}
		out = append(out, row)
	}
	return out
}

func oldestMatchID(matches []models.PublicMatch) uint64 {
	oldest := matches[0].MatchID
	for _, m := range matches[1:] {
		if m.MatchID < oldest {
			oldest = m.MatchID
		}
	}
	return oldest
}

// wait pauses between API calls and returns early if ctx is cancelled.
func (s *DotaScraper) wait(ctx context.Context) error {
	if s.delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(s.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
