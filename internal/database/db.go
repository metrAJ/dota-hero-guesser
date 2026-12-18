package database

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"doproj/internal/config"
	"doproj/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func InitDB(cfg *config.Config) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(buildDSN(cfg)), &gorm.Config{
		Logger: logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
			SlowThreshold: 200 * time.Millisecond,
			LogLevel:      logger.Warn,
			// "Not found" is an expected answer (no active round, unknown user).
			IgnoreRecordNotFoundError: true,
			// Never write values such as password hashes into the logs.
			ParameterizedQueries: true,
			Colorful:             false,
		}),
	})
	if err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	err = db.AutoMigrate(&models.Item{}, &models.Hero{}, &models.Puzzle{}, &models.User{}, &models.UserHistory{}, &models.MultiplayerMatch{})
	if err != nil {
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	if err := ensureOnePlayingRound(db); err != nil {
		return nil, err
	}
	return db, nil
}

// buildDSN builds a keyword/value connection string. Values are quoted so a
// password containing spaces or quotes cannot break or inject into the DSN,
// and optional settings are left out instead of being sent empty.
func buildDSN(cfg *config.Config) string {
	parts := []string{
		"host=" + quoteDSNValue(cfg.DBHost),
		"port=" + quoteDSNValue(cfg.DBPort),
		"user=" + quoteDSNValue(cfg.DBUser),
		"password=" + quoteDSNValue(cfg.DBPassword),
		"dbname=" + quoteDSNValue(cfg.DBName),
	}
	if cfg.DBSSLMode != "" {
		parts = append(parts, "sslmode="+quoteDSNValue(cfg.DBSSLMode))
	}
	if cfg.DBTimeZone != "" {
		parts = append(parts, "TimeZone="+quoteDSNValue(cfg.DBTimeZone))
	}
	return strings.Join(parts, " ")
}

// quoteDSNValue quotes v only when it needs it. Plain values stay bare
// because the GORM driver reads TimeZone out of the DSN without unquoting.
func quoteDSNValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t\r\n'\\") {
		return v
	}
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `'`, `\'`)
	return "'" + v + "'"
}

func ensureOnePlayingRound(db *gorm.DB) error {
	if err := db.Exec(`
		DELETE FROM user_histories AS older
		USING user_histories AS newer
		WHERE older.user_id = newer.user_id
		  AND older.status = 'playing'
		  AND newer.status = 'playing'
		  AND older.id < newer.id
	`).Error; err != nil {
		return fmt.Errorf("dedupe playing rounds: %w", err)
	}
	if err := db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_user_histories_one_playing
		ON user_histories (user_id)
		WHERE status = 'playing'
	`).Error; err != nil {
		return fmt.Errorf("create playing round index: %w", err)
	}
	return nil
}
