package scraper

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"doproj/internal/models"
)

// countingProvider counts sync runs and can fail the hero step.
type countingProvider struct {
	fakeProvider
	runs       atomic.Int32
	heroesFail bool
}

func (c *countingProvider) FetchHeroes(context.Context) ([]models.Hero, error) {
	c.runs.Add(1)
	if c.heroesFail {
		return nil, errors.New("opendota down")
	}
	return []models.Hero{{ID: 1, Name: "Axe"}}, nil
}

func (c *countingProvider) FetchItems(context.Context) ([]models.Item, error) {
	// The same ID twice must reach the repository once.
	return []models.Item{{ID: 1, Name: "Blink"}, {ID: 1, Name: "Blink"}, {ID: 2, Name: "BKB"}}, nil
}

func TestRunOnceKeepsGoingAfterAFailedStep(t *testing.T) {
	repo := &fakeRepo{}
	s := NewScraper(repo, &countingProvider{heroesFail: true})
	s.delay = 0

	err := s.RunOnce(context.Background(), 0)
	if err == nil {
		t.Fatal("RunOnce() returned nil, want the hero error")
	}
	if len(repo.items) != 2 {
		t.Fatalf("saved %d items, want 2 (items still sync, duplicates dropped)", len(repo.items))
	}
}

func TestScheduleRunsAtStartAndOnEachTick(t *testing.T) {
	provider := &countingProvider{}
	s := NewScraper(&fakeRepo{}, provider)
	s.delay = 0

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Schedule(ctx, 20*time.Millisecond, 0)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for provider.runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := provider.runs.Load(); got < 3 {
		t.Fatalf("ran %d times, want at least 3 (start + ticks)", got)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Schedule did not stop after cancel")
	}
}

func TestScheduleRunsImmediately(t *testing.T) {
	provider := &countingProvider{}
	s := NewScraper(&fakeRepo{}, provider)
	s.delay = 0

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Schedule(ctx, time.Hour, 0)

	deadline := time.Now().Add(2 * time.Second)
	for provider.runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if provider.runs.Load() != 1 {
		t.Fatalf("ran %d times before the first tick, want 1", provider.runs.Load())
	}
}

// blockingProvider hangs in the match-details call until its context ends,
// like a slow OpenDota request at shutdown.
type blockingProvider struct {
	countingProvider
	inRequest chan struct{}
}

func (b *blockingProvider) FetchMatchDetails(ctx context.Context, _ uint64) (*models.MatchDetailsResponse, error) {
	close(b.inRequest)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestScheduleStopsMidRequestOnCancel(t *testing.T) {
	provider := &blockingProvider{inRequest: make(chan struct{})}
	provider.pages = map[uint64][]models.PublicMatch{
		0: {{MatchID: 1, GameMode: gameModeTurbo, Duration: minimumDurationSeconds[gameModeTurbo]}},
	}
	s := NewScraper(&fakeRepo{}, provider)
	s.delay = 0

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Schedule(ctx, time.Hour, 5)
	}()

	select {
	case <-provider.inRequest:
	case <-time.After(2 * time.Second):
		t.Fatal("run never reached the match request")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Schedule did not stop while a request was in flight")
	}
}
