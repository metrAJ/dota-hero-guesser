package scraper

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"doproj/internal/models"
	"doproj/pkg/opendota"
)

const (
	// requestDelay keeps the scraper under the OpenDota free tier limit of
	// 60 requests per minute.
	requestDelay = 1100 * time.Millisecond
	// rateLimitPause is how long to wait after a 429 before trying again;
	// OpenDota's limit is per minute.
	rateLimitPause      = 65 * time.Second
	maxRateLimitRetries = 3
	// maxPagesPerRun bounds how far back one run pages through the public
	// match list (100 matches a page). Together with the per-run game limit
	// it keeps a sync every 30 minutes inside the free tier's daily quota,
	// even when the newest pages are full of event-mode games.
	maxPagesPerRun = 15
)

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
	repo           ScraperRepository
	dataProvider   DataProvider
	delay          time.Duration
	rateLimitPause time.Duration
}

func NewScraper(repo ScraperRepository, dataProvider DataProvider) *DotaScraper {
	return &DotaScraper{
		repo:           repo,
		dataProvider:   dataProvider,
		delay:          requestDelay,
		rateLimitPause: rateLimitPause,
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
	pages := 0
	for processedGames < limit && pages < maxPagesPerRun {
		var matches []models.PublicMatch
		err := s.withRateLimitRetry(ctx, func() error {
			var err error
			matches, err = s.dataProvider.FetchPublicMatches(ctx, lessThan)
			return err
		})
		if err != nil {
			return fmt.Errorf("fetch public matches: %w", err)
		}
		pages++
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
			var matchDetails *models.MatchDetailsResponse
			err := s.withRateLimitRetry(ctx, func() error {
				var err error
				matchDetails, err = s.dataProvider.FetchMatchDetails(ctx, match.MatchID)
				return err
			})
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
	log.Printf("scraper: %d puzzles added from %d matches (%d pages)", savedPuzzles, processedGames, pages)
	return nil
}

// withRateLimitRetry runs call, and when OpenDota says the minute's quota is
// used up, waits for it to reset and tries again a few times instead of
// abandoning the whole run.
func (s *DotaScraper) withRateLimitRetry(ctx context.Context, call func() error) error {
	for attempt := 0; ; attempt++ {
		err := call()
		if err == nil || !errors.Is(err, opendota.ErrRateLimited) || attempt >= maxRateLimitRetries {
			return err
		}
		log.Printf("scraper: rate limited, retrying in %s", s.rateLimitPause)
		if err := sleepCtx(ctx, s.rateLimitPause); err != nil {
			return err
		}
	}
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
	return sleepCtx(ctx, s.delay)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
