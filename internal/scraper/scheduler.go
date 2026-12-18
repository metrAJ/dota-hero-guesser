package scraper

import (
	"context"
	"errors"
	"log"
	"time"
)

// RunOnce does a full sync: heroes, items, then up to gamesPerRun new matches
// as puzzles. A failing step is reported but does not stop the later steps.
func (s *DotaScraper) RunOnce(ctx context.Context, gamesPerRun int) error {
	var errs []error
	if err := s.SeedHeroes(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := s.SeedItems(ctx); err != nil {
		errs = append(errs, err)
	}
	if gamesPerRun > 0 {
		if err := s.SeedPuzzles(ctx, gamesPerRun); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Schedule runs RunOnce right away and then every interval until ctx is
// cancelled. It blocks, so start it in its own goroutine. Runs never overlap:
// if one takes longer than interval, the next starts as soon as it finishes.
func (s *DotaScraper) Schedule(ctx context.Context, interval time.Duration, gamesPerRun int) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		start := time.Now()
		err := s.RunOnce(ctx, gamesPerRun)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("scraper: run finished with errors after %s: %v", time.Since(start).Round(time.Second), err)
		} else {
			log.Printf("scraper: run finished in %s, next in %s", time.Since(start).Round(time.Second), interval)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
