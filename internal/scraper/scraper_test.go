package scraper

import (
	"context"
	"testing"

	"doproj/internal/models"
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
}

func (f *fakeProvider) FetchHeroes(context.Context) ([]models.Hero, error) { return nil, nil }
func (f *fakeProvider) FetchItems(context.Context) ([]models.Item, error)  { return nil, nil }
func (f *fakeProvider) FetchPublicMatches(_ context.Context, lessThan uint64) ([]models.PublicMatch, error) {
	return f.pages[lessThan], nil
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
	long := minimumTurboGameDurationSeconds
	provider := &fakeProvider{pages: map[uint64][]models.PublicMatch{
		0:  {{MatchID: 20, GameMode: gameModeTurbo, Duration: long}, {MatchID: 15, GameMode: 1, Duration: long}},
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
