package repository

import (
	"context"
	"testing"

	"doproj/internal/config"
	"doproj/internal/database"
	"doproj/internal/models"

	"gorm.io/gorm"
)

// These are integration tests against a real, seeded PostgreSQL database.
// They are skipped unless the DB_* / REDIS_ADDR / JWT_SECRET environment is set.

func openTestRepo(t *testing.T) (*GormRepo, *gorm.DB) {
	t.Helper()
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Skipf("config unavailable: %v", err)
	}
	db, err := database.InitDB(cfg)
	if err != nil {
		t.Skipf("database unavailable: %v", err)
	}
	return NewGormRepo(db), db
}

func TestGetItemsByIDsKeepsOrder(t *testing.T) {
	ctx := context.Background()
	repo, db := openTestRepo(t)

	var ids []int64
	if err := db.Model(&models.Item{}).Order("id DESC").Limit(3).Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Skip("no items seeded")
	}
	items, err := repo.GetItemsByIDs(ctx, append(ids, -1))
	if err != nil {
		t.Fatalf("GetItemsByIDs: %v", err)
	}
	if len(items) != len(ids) {
		t.Fatalf("got %d items, want %d (unknown IDs are skipped)", len(items), len(ids))
	}
	for i, item := range items {
		if int64(item.ID) != ids[i] {
			t.Fatalf("item %d has ID %d, want %d", i, item.ID, ids[i])
		}
	}
}

func TestGameFlow(t *testing.T) {
	ctx := context.Background()
	repo, db := openTestRepo(t)

	testUser := models.User{Username: "test_user_repo", Password: "test_password"}
	cleanup := func() {
		var stale models.User
		if db.Where("username = ?", testUser.Username).First(&stale).Error == nil {
			db.Where("user_id = ?", stale.ID).Delete(&models.UserHistory{})
			db.Delete(&stale)
		}
	}
	cleanup() // in case an earlier run crashed
	if err := db.Create(&testUser).Error; err != nil {
		t.Fatalf("create test user: %v", err)
	}
	t.Cleanup(cleanup)

	round, puzzle, err := repo.GetGameRound(ctx, testUser.ID)
	if err != nil {
		t.Skipf("no puzzle available: %v", err)
	}
	if round.Status != models.StatusPlaying || round.Attempts != 0 {
		t.Fatalf("new round = status %q, %d attempts", round.Status, round.Attempts)
	}

	again, _, err := repo.GetGameRound(ctx, testUser.ID)
	if err != nil || again.ID != round.ID {
		t.Fatalf("second GetGameRound = %v, %v; want the same round %d", again, err, round.ID)
	}

	wrong := func(h *models.UserHistory, _ *models.Puzzle) (string, int) {
		return models.StatusPlaying, h.Attempts + 1
	}
	for i := 0; i < 2; i++ {
		if _, _, applied, err := repo.SettleRound(ctx, testUser.ID, round.ID, wrong); err != nil || !applied {
			t.Fatalf("wrong guess %d: applied=%v err=%v", i+1, applied, err)
		}
	}

	win := func(h *models.UserHistory, p *models.Puzzle) (string, int) {
		if p.ID != puzzle.ID {
			t.Errorf("settle got puzzle %d, want %d", p.ID, puzzle.ID)
		}
		return models.StatusWon, h.Attempts
	}
	settled, _, applied, err := repo.SettleRound(ctx, testUser.ID, round.ID, win)
	if err != nil || !applied {
		t.Fatalf("winning guess: applied=%v err=%v", applied, err)
	}
	if settled.Status != models.StatusWon || settled.Attempts != 2 {
		t.Fatalf("settled round = status %q, %d attempts", settled.Status, settled.Attempts)
	}

	// A repeated guess on a finished round must not count twice.
	if _, _, applied, err := repo.SettleRound(ctx, testUser.ID, round.ID, win); err != nil || applied {
		t.Fatalf("repeat guess: applied=%v err=%v", applied, err)
	}

	var updated models.User
	if err := db.First(&updated, testUser.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.Wins != 1 || updated.Losses != 0 {
		t.Fatalf("user stats = %d wins, %d losses; want 1, 0", updated.Wins, updated.Losses)
	}
}

func TestFinishMultiplayerMatchCountsOnce(t *testing.T) {
	ctx := context.Background()
	repo, db := openTestRepo(t)

	names := []string{"test_duel_a", "test_duel_b"}
	cleanup := func() {
		var ids []uint
		db.Model(&models.User{}).Where("username IN ?", names).Pluck("id", &ids)
		if len(ids) > 0 {
			db.Unscoped().Where("player1_id IN ? OR player2_id IN ?", ids, ids).Delete(&models.MultiplayerMatch{})
			db.Where("id IN ?", ids).Delete(&models.User{})
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	a := models.User{Username: names[0], Password: "x"}
	b := models.User{Username: names[1], Password: "x"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&b).Error; err != nil {
		t.Fatal(err)
	}

	puzzle, err := repo.FindUnplayedMutualPuzzle(ctx, a.ID, b.ID)
	if err != nil {
		t.Skipf("no puzzle available: %v", err)
	}
	match := &models.MultiplayerMatch{Player1ID: a.ID, Player2ID: b.ID, PuzzleID: puzzle.ID, Status: models.StatusPlaying}
	if err := repo.CreateMultiplayerMatch(ctx, match); err != nil {
		t.Fatal(err)
	}

	// The puzzle is now taken for both players.
	if again, err := repo.FindUnplayedMutualPuzzle(ctx, a.ID, b.ID); err == nil && again.ID == puzzle.ID {
		t.Fatalf("puzzle %d offered again after being used in a duel", puzzle.ID)
	}

	match.Status = models.StatusCompleted
	match.WinnerID = a.ID
	for i := 0; i < 2; i++ {
		if err := repo.FinishMultiplayerMatch(ctx, match); err != nil {
			t.Fatal(err)
		}
	}
	var gotA, gotB models.User
	db.First(&gotA, a.ID)
	db.First(&gotB, b.ID)
	if gotA.Wins != 1 || gotA.Losses != 0 || gotB.Wins != 0 || gotB.Losses != 1 {
		t.Fatalf("stats a=%d/%d b=%d/%d, want 1/0 and 0/1", gotA.Wins, gotA.Losses, gotB.Wins, gotB.Losses)
	}
	var stored models.MultiplayerMatch
	db.First(&stored, match.ID)
	if stored.Status != models.StatusCompleted || stored.WinnerID != a.ID {
		t.Fatalf("stored match = %q winner %d", stored.Status, stored.WinnerID)
	}
}
