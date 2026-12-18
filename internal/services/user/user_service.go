package user

import (
	"context"
	"doproj/internal/auth"
	"doproj/internal/models"
	"errors"
	"fmt"
	"regexp"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

const (
	minPasswordRunes = 8
	// bcrypt only accepts the first 72 bytes of a password.
	maxPasswordBytes = 72
	leaderboardSize  = 10
)

var (
	ErrUsernameTaken      = errors.New("username already taken")
	ErrInvalidCredentials = errors.New("invalid username or password")

	validUsername = regexp.MustCompile(`^[a-zA-Z0-9_]{3,20}$`)

	// dummyPasswordHash is compared against when a username does not exist, so
	// a failed login takes as long whether or not the user exists.
	dummyPasswordHash = mustHash("invalid-password-placeholder")
)

func mustHash(password string) []byte {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return hash
}

type UserRepository interface {
	GetTopPlayers(ctx context.Context, limit int) ([]models.User, error)
	CreateUser(ctx context.Context, user *models.User) error
	GetUserByUsername(ctx context.Context, username string) (*models.User, error)
	GetUserByID(ctx context.Context, userID uint) (*models.User, error)
}

type UserService struct {
	repo         UserRepository
	tokenManager *auth.TokenManager
}

func NewUserService(repo UserRepository, tm *auth.TokenManager) *UserService {
	return &UserService{
		repo:         repo,
		tokenManager: tm,
	}
}

func (s *UserService) GetUserByID(ctx context.Context, userID uint) (*models.User, error) {
	return s.repo.GetUserByID(ctx, userID)
}

// CreateUser validates the credentials, hashes the password and stores the user.
func (s *UserService) CreateUser(ctx context.Context, user *models.User) error {
	if !validUsername.MatchString(user.Username) {
		return &ValidationError{Message: "Invalid username: must be 3-20 characters and contain only letters, numbers, or underscores"}
	}
	if err := validatePasswordComplexity(user.Password); err != nil {
		return err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(user.Password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	user.Password = string(hashedPassword)
	if err := s.repo.CreateUser(ctx, user); err != nil {
		if isUniqueViolation(err) {
			return ErrUsernameTaken
		}
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// LoginUser checks the credentials and returns a signed session token.
func (s *UserService) LoginUser(ctx context.Context, username, plaintextPassword string) (string, error) {
	user, err := s.repo.GetUserByUsername(ctx, username)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	hash := dummyPasswordHash
	if user != nil {
		hash = []byte(user.Password)
	}
	passwordErr := bcrypt.CompareHashAndPassword(hash, []byte(plaintextPassword))
	if user == nil || passwordErr != nil {
		return "", ErrInvalidCredentials
	}
	token, err := s.tokenManager.GenerateToken(user.ID)
	if err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return token, nil
}

func (s *UserService) GetTopPlayers(ctx context.Context) ([]models.User, error) {
	return s.repo.GetTopPlayers(ctx, leaderboardSize)
}

func validatePasswordComplexity(password string) error {
	if utf8.RuneCountInString(password) < minPasswordRunes {
		return &ValidationError{Message: fmt.Sprintf("Password must be at least %d characters long", minPasswordRunes)}
	}
	if len(password) > maxPasswordBytes {
		return &ValidationError{Message: fmt.Sprintf("Password cannot exceed %d bytes", maxPasswordBytes)}
	}
	var hasUpper, hasLower, hasNumber, hasSpecial bool
	for _, char := range password {
		switch {
		case unicode.IsUpper(char):
			hasUpper = true
		case unicode.IsLower(char):
			hasLower = true
		case unicode.IsNumber(char):
			hasNumber = true
		case unicode.IsPunct(char) || unicode.IsSymbol(char):
			hasSpecial = true
		}
		if hasUpper && hasLower && hasNumber && hasSpecial {
			return nil
		}
	}
	return &ValidationError{Message: "Password must contain at least one number, one uppercase and lowercase letters, one special character"}
}
