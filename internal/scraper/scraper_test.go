package scraper

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"doproj/internal/models"
	"doproj/pkg/opendota"
)

type fakeRepo struct {
	puzzles []models.Puzzle
	items   []models.Item
}

func (f *fakeRepo) SaveHeroes(context.Context, []models.Hero) error { return nil }
func (f *fakeRepo) SaveItems(_ context.Context, items []models.Item) error {
	f.items = append(f.items, items...)
	return nil
}
func (f *fakeRepo) SavePuzzle(_ context.Context, p *models.Puzzle) error {
	f.puzzles = append(f.puzzles, *p)
	return nil
}
func (f *fakeRepo) GetProcessedMatchIDs(context.Context) (map[uint64]bool, error) {
	return map[uint64]bool{}, nil
}

type fakeProvider struct {
	pages map[uint64][]models.PublicMatch
	// rateLimited makes the next N public-match requests fail with a 429.
	rateLimited int
	pageCalls   int
}

func (f *fakeProvider) FetchHeroes(context.Context) ([]models.Hero, error) { return nil, nil }
func (f *fakeProvider) FetchItems(context.Context) ([]models.Item, error)  { return nil, nil }
func (f *fakeProvider) FetchPublicMatches(_ context.Context, lessThan uint64) ([]models.PublicMatch, error) {
	f.pageCalls++
	if f.rateLimited > 0 {
		f.rateLimited--
		return nil, fmt.Errorf("%w: minute limit", opendota.ErrRateLimited)
	}
	if page, ok := f.pages[lessThan]; ok {
		return page, nil
	}
	if f.pages == nil {
		// Endless feed of event-mode games, each page older than the last.
		start := lessThan
		if start == 0 {
			start = 1_000_000
		}
		return []models.PublicMatch{{MatchID: start - 1, GameMode: 19, Duration: 3600}}, nil
	}
	return nil, nil
}
func (f *fakeProvider) FetchMatchDetails(_ context.Context, id uint64) (*models.MatchDetailsResponse, error) {
	return &models.MatchDetailsResponse{
		MatchID:    id,
		RadiantWin: true,
		Players: []models.MatchPlayer{
			{HeroID: 1, PlayerSlot: 0, Item0: 1, Item1: 2, Item2: 3, Item3: 4, Item4: 5, Item5: 6, BackPack0: 7},
			{HeroID: 2, PlayerSlot: 128, Item0: 1, Item1: 2, Item2: 3, Item3: 4, Item4: 5, Item5: 6},
			{HeroID: 3, PlayerSlot: 1, Item0: 1}, // incomplete build
		},
	}, nil
}

func TestSeedPuzzlesPagesBackwards(t *testing.T) {
	long := minimumDurationSeconds[gameModeTurbo]
	provider := &fakeProvider{pages: map[uint64][]models.PublicMatch{
		0:  {{MatchID: 20, GameMode: gameModeTurbo, Duration: long}, {MatchID: 15, GameMode: gameModeAllPick, Duration: long}}, // All Pick, too short
		15: {{MatchID: 10, GameMode: gameModeTurbo, Duration: long}},
	}}
	repo := &fakeRepo{}
	s := NewScraper(repo, provider)
	s.delay = 0

	if err := s.SeedPuzzles(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	// Two eligible matches with two complete builds each.
	if len(repo.puzzles) != 4 {
		t.Fatalf("saved %d puzzles, want 4", len(repo.puzzles))
	}
	if !repo.puzzles[0].IsWon || repo.puzzles[1].IsWon {
		t.Fatalf("radiant/dire outcome wrong: %+v", repo.puzzles[:2])
	}
	if len(repo.puzzles[0].BackPackIDs) != 1 {
		t.Fatalf("backpack = %v", repo.puzzles[0].BackPackIDs)
	}
}

func TestSeedPuzzlesRetriesAfterRateLimit(t *testing.T) {
	long := minimumDurationSeconds[gameModeTurbo]
	provider := &fakeProvider{
		pages:       map[uint64][]models.PublicMatch{0: {{MatchID: 5, GameMode: gameModeTurbo, Duration: long}}},
		rateLimited: 2,
	}
	repo := &fakeRepo{}
	s := NewScraper(repo, provider)
	s.delay = 0
	s.rateLimitPause = 0

	if err := s.SeedPuzzles(context.Background(), 5); err != nil {
		t.Fatalf("run should survive two 429s: %v", err)
	}
	if len(repo.puzzles) != 2 {
		t.Fatalf("saved %d puzzles, want 2", len(repo.puzzles))
	}
}

func TestSeedPuzzlesGivesUpAfterRepeatedRateLimits(t *testing.T) {
	provider := &fakeProvider{rateLimited: maxRateLimitRetries + 1}
	s := NewScraper(&fakeRepo{}, provider)
	s.delay = 0
	s.rateLimitPause = 0

	err := s.SeedPuzzles(context.Background(), 5)
	if !errors.Is(err, opendota.ErrRateLimited) {
		t.Fatalf("err = %v, want rate limit error", err)
	}
}

func TestSeedPuzzlesStopsAtPageLimit(t *testing.T) {
	provider := &fakeProvider{} // only event-mode games, forever
	s := NewScraper(&fakeRepo{}, provider)
	s.delay = 0

	if err := s.SeedPuzzles(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if provider.pageCalls != maxPagesPerRun {
		t.Fatalf("fetched %d pages, want %d", provider.pageCalls, maxPagesPerRun)
	}
}

func TestNextPageCursorJumpsBackOverEmptyPages(t *testing.T) {
	lessThan, skip := nextPageCursor(1_000_000, 0, true)
	if lessThan != 1_000_000 || skip != 0 {
		t.Fatalf("after a useful page: %d, %d", lessThan, skip)
	}
	lessThan, skip = nextPageCursor(1_000_000, 0, false)
	if lessThan != 1_000_000-initialSkipMatchIDs || skip != initialSkipMatchIDs {
		t.Fatalf("first empty page: %d, %d", lessThan, skip)
	}
	_, skip = nextPageCursor(900_000, skip, false)
	if skip != 2*initialSkipMatchIDs {
		t.Fatalf("second empty page should double the gap, got %d", skip)
	}
	_, skip = nextPageCursor(900_000, maxSkipMatchIDs, false)
	if skip != maxSkipMatchIDs {
		t.Fatalf("gap should stop growing at %d, got %d", maxSkipMatchIDs, skip)
	}
	if lessThan, _ = nextPageCursor(100, maxSkipMatchIDs, false); lessThan != 1 {
		t.Fatalf("cursor must not underflow, got %d", lessThan)
	}
}

func TestSeedPuzzlesSkipsPastEventGames(t *testing.T) {
	long := minimumDurationSeconds[gameModeTurbo]
	event := models.PublicMatch{GameMode: 19, Duration: long}
	page := func(id uint64, m models.PublicMatch) []models.PublicMatch {
		m.MatchID = id
		return []models.PublicMatch{m}
	}
	provider := &fakeProvider{pages: map[uint64][]models.PublicMatch{
		0:               page(100_000, event),
		100_000 - 5_000: page(94_000, event),
		94_000 - 10_000: page(83_000, models.PublicMatch{GameMode: gameModeTurbo, Duration: long}),
	}}
	repo := &fakeRepo{}
	s := NewScraper(repo, provider)
	s.delay = 0

	if err := s.SeedPuzzles(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if len(repo.puzzles) != 2 || repo.puzzles[0].MatchID != 83_000 {
		t.Fatalf("puzzles = %+v, want the Turbo match found after two jumps", repo.puzzles)
	}
}
