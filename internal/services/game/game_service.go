package game

import (
	"context"
	"errors"

	"doproj/internal/models"
	"doproj/internal/repository"

	"gorm.io/gorm"
)

var (
	ErrNoPuzzles    = errors.New("no puzzles left")
	ErrInvalidRound = errors.New("invalid or completed round")
)

// Hints unlock as wrong guesses pile up; the next wrong guess after the last
// hint loses the round.
const (
	hintMatchOutcomeAt = 1
	hintBackpackAt     = 2
	hintAttributeAt    = 3
	maxWrongGuesses    = 5
)

type GameRepository interface {
	GetGameRound(ctx context.Context, userID uint) (*models.UserHistory, *models.Puzzle, error)
	SettleRound(ctx context.Context, userID, roundID uint, settle repository.SettleFunc) (*models.UserHistory, *models.Puzzle, bool, error)
	GetItemsByIDs(ctx context.Context, itemIDs []int64) ([]models.Item, error)
	GetHeroByID(ctx context.Context, heroID uint) (*models.Hero, error)
	GetAllHeroes(ctx context.Context) ([]models.Hero, error)
}

type GameService struct {
	repo GameRepository
}

func NewGameService(repo GameRepository) *GameService {
	return &GameService{repo: repo}
}

// GetGameView returns the user's current round, starting a new one if needed.
func (s *GameService) GetGameView(ctx context.Context, userID uint) (*models.GameStateResponse, error) {
	history, puzzle, err := s.repo.GetGameRound(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNoPuzzles
		}
		return nil, err
	}
	return s.buildGameResponse(ctx, history, puzzle, "Guess the Hero!")
}

// ProcessGuess settles one guess on a round in progress.
func (s *GameService) ProcessGuess(ctx context.Context, userID, roundID, guessID uint) (*models.GameStateResponse, error) {
	// A repeated guess on a finished round (e.g. a double click) is not an
	// error: it returns the final state without changing anything.
	history, puzzle, _, err := s.repo.SettleRound(ctx, userID, roundID, func(h *models.UserHistory, p *models.Puzzle) (string, int) {
		return settleGuess(h.Attempts, guessID, p.HeroID)
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidRound
		}
		return nil, err
	}
	return s.buildGameResponse(ctx, history, puzzle, guessMessage(history))
}

// settleGuess returns the round status and wrong-guess count after a guess.
func settleGuess(attempts int, guessID, heroID uint) (string, int) {
	if guessID == heroID {
		return models.StatusWon, attempts
	}
	attempts++
	if attempts >= maxWrongGuesses {
		return models.StatusLost, attempts
	}
	return models.StatusPlaying, attempts
}

func guessMessage(history *models.UserHistory) string {
	switch history.Status {
	case models.StatusWon:
		return "Correct! You WON!"
	case models.StatusLost:
		return "Wrong! You LOST!"
	}
	switch history.Attempts {
	case hintMatchOutcomeAt:
		return "Wrong! Here is Dota match outcome."
	case hintBackpackAt:
		return "Wrong! Here is Backpack Items."
	case hintAttributeAt:
		return "Wrong! Here is Hero Attribute."
	case maxWrongGuesses - 1:
		return "Wrong! Last try."
	default:
		return "Guess the Hero!"
	}
}

func (s *GameService) buildGameResponse(ctx context.Context, history *models.UserHistory, puzzle *models.Puzzle, message string) (*models.GameStateResponse, error) {
	mainItems, err := s.repo.GetItemsByIDs(ctx, puzzle.ItemIDs)
	if err != nil {
		return nil, err
	}
	response := &models.GameStateResponse{
		RoundID:   history.ID,
		Attempts:  history.Attempts,
		Status:    history.Status,
		Message:   message,
		MainItems: mainItems,
	}
	finished := history.Status != models.StatusPlaying

	if history.Attempts >= hintMatchOutcomeAt {
		isWon := puzzle.IsWon
		response.MatchWon = &isWon
	}
	if history.Attempts >= hintBackpackAt {
		backpackItems, err := s.repo.GetItemsByIDs(ctx, puzzle.BackPackIDs)
		if err != nil {
			return nil, err
		}
		response.BackpackItems = backpackItems
	}
	if finished || history.Attempts >= hintAttributeAt {
		hero, err := s.repo.GetHeroByID(ctx, puzzle.HeroID)
		if err != nil {
			return nil, err
		}
		if history.Attempts >= hintAttributeAt {
			response.HeroAttribute = hero.Type
		}
		if finished {
			response.CorrectHero = hero.Name
		}
	}
	return response, nil
}

func (s *GameService) GetAllHeroes(ctx context.Context) ([]models.Hero, error) {
	return s.repo.GetAllHeroes(ctx)
}
