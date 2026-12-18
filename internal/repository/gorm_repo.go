package repository

import (
	"context"
	"errors"

	"doproj/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GormRepo struct {
	db *gorm.DB
}

func NewGormRepo(db *gorm.DB) *GormRepo {
	return &GormRepo{db: db}
}

// ---- Scraper ----

const upsertBatchSize = 200

// SaveHeroes inserts or updates heroes by ID.
func (r *GormRepo) SaveHeroes(ctx context.Context, heroes []models.Hero) error {
	if len(heroes) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).
		CreateInBatches(heroes, upsertBatchSize).Error
}

// SaveItems inserts or updates items by ID.
func (r *GormRepo) SaveItems(ctx context.Context, items []models.Item) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).
		CreateInBatches(items, upsertBatchSize).Error
}

func (r *GormRepo) SavePuzzle(ctx context.Context, puzzle *models.Puzzle) error {
	return r.db.WithContext(ctx).Create(puzzle).Error
}

func (r *GormRepo) GetProcessedMatchIDs(ctx context.Context) (map[uint64]bool, error) {
	var matchIDs []uint64
	err := r.db.WithContext(ctx).
		Model(&models.Puzzle{}).
		Distinct("match_id").
		Pluck("match_id", &matchIDs).Error
	if err != nil {
		return nil, err
	}
	processed := make(map[uint64]bool, len(matchIDs))
	for _, id := range matchIDs {
		processed[id] = true
	}
	return processed, nil
}

// ---- Catalogue ----

// GetItemsByIDs returns the items in the order of itemIDs, skipping unknown IDs.
func (r *GormRepo) GetItemsByIDs(ctx context.Context, itemIDs []int64) ([]models.Item, error) {
	result := []models.Item{}
	if len(itemIDs) == 0 {
		return result, nil
	}
	var dbItems []models.Item
	if err := r.db.WithContext(ctx).Where("id IN ?", itemIDs).Find(&dbItems).Error; err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Item, len(dbItems))
	for _, item := range dbItems {
		byID[int64(item.ID)] = item
	}
	for _, id := range itemIDs {
		if item, ok := byID[id]; ok {
			result = append(result, item)
		}
	}
	return result, nil
}

func (r *GormRepo) GetHeroByID(ctx context.Context, heroID uint) (*models.Hero, error) {
	var hero models.Hero
	if err := r.db.WithContext(ctx).First(&hero, heroID).Error; err != nil {
		return nil, err
	}
	return &hero, nil
}

func (r *GormRepo) GetAllHeroes(ctx context.Context) ([]models.Hero, error) {
	heroes := []models.Hero{}
	err := r.db.WithContext(ctx).Order("name").Find(&heroes).Error
	return heroes, err
}

// ---- Solo game ----

func findUnplayedPuzzle(tx *gorm.DB, userID uint) (*models.Puzzle, error) {
	var puzzle models.Puzzle
	playedByUser := tx.Session(&gorm.Session{NewDB: true}).
		Model(&models.UserHistory{}).Select("puzzle_id").Where("user_id = ?", userID)
	err := tx.Where("id NOT IN (?)", playedByUser).Order("RANDOM()").First(&puzzle).Error
	if err != nil {
		return nil, err
	}
	return &puzzle, nil
}

// GetGameRound returns the user's round in progress, or starts a new one on a
// puzzle the user has not seen. The user row is locked so concurrent requests
// cannot start two rounds at once.
func (r *GormRepo) GetGameRound(ctx context.Context, userID uint) (*models.UserHistory, *models.Puzzle, error) {
	var history models.UserHistory
	var puzzle models.Puzzle
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			return err
		}
		err := tx.Where("user_id = ? AND status = ?", userID, models.StatusPlaying).First(&history).Error
		if err == nil {
			return tx.First(&puzzle, history.PuzzleID).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		found, err := findUnplayedPuzzle(tx, userID)
		if err != nil {
			return err
		}
		puzzle = *found
		history = models.UserHistory{
			UserID:   userID,
			PuzzleID: puzzle.ID,
			Status:   models.StatusPlaying,
		}
		return tx.Create(&history).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &history, &puzzle, nil
}

// SettleFunc decides the outcome of a guess: the new status and attempt count.
type SettleFunc func(*models.UserHistory, *models.Puzzle) (status string, attempts int)

// SettleRound applies settle to a round in progress under a row lock and
// records a win or loss on the user. applied is false when the round was
// already finished, in which case nothing changes.
func (r *GormRepo) SettleRound(ctx context.Context, userID, roundID uint, settle SettleFunc) (*models.UserHistory, *models.Puzzle, bool, error) {
	var history models.UserHistory
	var puzzle models.Puzzle
	applied := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", roundID, userID).
			First(&history).Error
		if err != nil {
			return err
		}
		if err := tx.First(&puzzle, history.PuzzleID).Error; err != nil {
			return err
		}
		if history.Status != models.StatusPlaying {
			return nil
		}
		newStatus, newAttempts := settle(&history, &puzzle)
		if newStatus == "" {
			newStatus = models.StatusPlaying
		}
		err = tx.Model(&models.UserHistory{}).Where("id = ?", history.ID).
			Updates(map[string]interface{}{"attempts": newAttempts, "status": newStatus}).Error
		if err != nil {
			return err
		}
		applied = true
		history.Attempts = newAttempts
		history.Status = newStatus
		switch newStatus {
		case models.StatusWon:
			return incrementStat(tx, userID, "wins")
		case models.StatusLost:
			return incrementStat(tx, userID, "losses")
		}
		return nil
	})
	if err != nil {
		return nil, nil, false, err
	}
	return &history, &puzzle, applied, nil
}

// incrementStat adds one to the wins or losses column of a user.
func incrementStat(tx *gorm.DB, userID uint, column string) error {
	if column != "wins" && column != "losses" {
		return errors.New("unknown stat column " + column)
	}
	return tx.Model(&models.User{}).Where("id = ?", userID).
		Update(column, gorm.Expr(column+" + 1")).Error
}

// ---- Users ----

func (r *GormRepo) CreateUser(ctx context.Context, user *models.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

func (r *GormRepo) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	var user models.User
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *GormRepo) GetUserByID(ctx context.Context, userID uint) (*models.User, error) {
	var user models.User
	if err := r.db.WithContext(ctx).First(&user, userID).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *GormRepo) GetTopPlayers(ctx context.Context, limit int) ([]models.User, error) {
	var users []models.User
	err := r.db.WithContext(ctx).
		Where("wins > 0").
		Order("wins DESC").Order("losses ASC").Order("id ASC").
		Limit(limit).
		Find(&users).Error
	return users, err
}

// ---- Duels ----

// FindUnplayedMutualPuzzle picks a puzzle neither player has seen, solo or in a duel.
func (r *GormRepo) FindUnplayedMutualPuzzle(ctx context.Context, p1ID, p2ID uint) (*models.Puzzle, error) {
	var puzzle models.Puzzle
	query := `
		SELECT p.* FROM puzzles p
		WHERE NOT EXISTS (
			SELECT 1 FROM user_histories h
			WHERE h.puzzle_id = p.id AND h.user_id IN (@p1, @p2)
		)
		AND NOT EXISTS (
			SELECT 1 FROM multiplayer_matches m
			WHERE m.puzzle_id = p.id
			  AND m.deleted_at IS NULL
			  AND m.status <> @aborted
			  AND (m.player1_id IN (@p1, @p2) OR m.player2_id IN (@p1, @p2))
		)
		ORDER BY RANDOM()
		LIMIT 1`
	err := r.db.WithContext(ctx).Raw(query, map[string]interface{}{
		"p1":      p1ID,
		"p2":      p2ID,
		"aborted": models.StatusAborted,
	}).Scan(&puzzle).Error
	if err != nil {
		return nil, err
	}
	if puzzle.ID == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &puzzle, nil
}

func (r *GormRepo) CreateMultiplayerMatch(ctx context.Context, match *models.MultiplayerMatch) error {
	return r.db.WithContext(ctx).Omit(clause.Associations).Create(match).Error
}

// FinishMultiplayerMatch stores the final status of a duel and, for a
// completed duel with a winner, records the win and the loss. It runs once:
// a match that is no longer "playing" is left as it is.
func (r *GormRepo) FinishMultiplayerMatch(ctx context.Context, match *models.MultiplayerMatch) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.MultiplayerMatch{}).
			Where("id = ? AND status = ?", match.ID, models.StatusPlaying).
			Updates(map[string]interface{}{"status": match.Status, "winner_id": match.WinnerID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 || match.Status != models.StatusCompleted || match.WinnerID == 0 {
			return nil
		}
		for _, playerID := range []uint{match.Player1ID, match.Player2ID} {
			column := "losses"
			if playerID == match.WinnerID {
				column = "wins"
			}
			if err := incrementStat(tx, playerID, column); err != nil {
				return err
			}
		}
		return nil
	})
}
