package game

import (
	"context"
	"sync"
	"testing"

	"doproj/internal/models"
	"doproj/internal/repository"
)

type fakeGameRepo struct {
	mu      sync.Mutex
	history models.UserHistory
	puzzle  models.Puzzle
	hero    models.Hero
	wins    int
}

func (f *fakeGameRepo) GetGameRound(context.Context, uint) (*models.UserHistory, *models.Puzzle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.history
	p := f.puzzle
	return &h, &p, nil
}

func (f *fakeGameRepo) GetItemsByIDs(context.Context, []int64) ([]models.Item, error) {
	return []models.Item{}, nil
}

func (f *fakeGameRepo) GetHeroByID(context.Context, uint) (*models.Hero, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	hero := f.hero
	return &hero, nil
}

func (f *fakeGameRepo) SettleRound(_ context.Context, _, _ uint, settle repository.SettleFunc) (*models.UserHistory, *models.Puzzle, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.history.Status != models.StatusPlaying {
		h := f.history
		p := f.puzzle
		return &h, &p, false, nil
	}
	status, attempts := settle(&f.history, &f.puzzle)
	f.history.Attempts = attempts
	if status != "" && status != models.StatusPlaying {
		f.history.Status = status
		if status == models.StatusWon {
			f.wins++
		}
	}
	h := f.history
	p := f.puzzle
	return &h, &p, true, nil
}

func (f *fakeGameRepo) GetAllHeroes(context.Context) ([]models.Hero, error) {
	return []models.Hero{f.hero}, nil
}

func TestParallelWinningGuessesIncrementOnce(t *testing.T) {
	repo := &fakeGameRepo{
		history: models.UserHistory{ID: 1, UserID: 1, Status: models.StatusPlaying},
		puzzle:  models.Puzzle{ID: 2, HeroID: 9},
		hero:    models.Hero{ID: 9, Name: "Axe", Type: "str"},
	}
	service := NewGameService(repo)

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			if _, err := service.ProcessGuess(context.Background(), 1, 1, 9); err != nil {
				t.Errorf("ProcessGuess: %v", err)
			}
		}()
	}
	wg.Wait()

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.wins != 1 {
		t.Fatalf("wins = %d, want 1", repo.wins)
	}
}

func TestSettleGuess(t *testing.T) {
	tests := []struct {
		name         string
		attempts     int
		guess        uint
		wantStatus   string
		wantAttempts int
	}{
		{"correct first try", 0, 9, models.StatusWon, 0},
		{"correct after hints", 3, 9, models.StatusWon, 3},
		{"first wrong guess", 0, 1, models.StatusPlaying, 1},
		{"second to last wrong guess", maxWrongGuesses - 2, 1, models.StatusPlaying, maxWrongGuesses - 1},
		{"last wrong guess loses", maxWrongGuesses - 1, 1, models.StatusLost, maxWrongGuesses},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, attempts := settleGuess(tt.attempts, tt.guess, 9)
			if status != tt.wantStatus || attempts != tt.wantAttempts {
				t.Fatalf("settleGuess(%d) = (%s, %d), want (%s, %d)", tt.attempts, status, attempts, tt.wantStatus, tt.wantAttempts)
			}
		})
	}
}

func TestHintsUnlockWithAttempts(t *testing.T) {
	repo := &fakeGameRepo{
		history: models.UserHistory{ID: 1, UserID: 1, Status: models.StatusPlaying},
		puzzle:  models.Puzzle{ID: 2, HeroID: 9, IsWon: true},
		hero:    models.Hero{ID: 9, Name: "Axe", Type: "str"},
	}
	service := NewGameService(repo)
	ctx := context.Background()

	resp, err := service.ProcessGuess(ctx, 1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if resp.MatchWon == nil || resp.HeroAttribute != "" || resp.CorrectHero != "" {
		t.Fatalf("after 1 wrong guess: %+v", resp)
	}
	for i := 0; i < 2; i++ {
		if resp, err = service.ProcessGuess(ctx, 1, 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	if resp.HeroAttribute != "str" || resp.CorrectHero != "" {
		t.Fatalf("after 3 wrong guesses: %+v", resp)
	}
	for i := 0; i < 2; i++ {
		if resp, err = service.ProcessGuess(ctx, 1, 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	if resp.Status != models.StatusLost || resp.CorrectHero != "Axe" {
		t.Fatalf("after %d wrong guesses: %+v", maxWrongGuesses, resp)
	}
}
