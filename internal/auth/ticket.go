package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	ticketKeyPrefix = "auth_ticket:"
	ticketTTL       = 15 * time.Second
)

var (
	ErrInvalidTicket = errors.New("invalid or expired ticket")
	ErrTicketStore   = errors.New("ticket store unavailable")
)

// RedisTicketStore issues short-lived, single-use tickets that let a browser
// open a WebSocket without putting its JWT in the URL.
type RedisTicketStore struct {
	redisClient *redis.Client
}

func NewRedisTicketStore(redisClient *redis.Client) *RedisTicketStore {
	return &RedisTicketStore{redisClient: redisClient}
}

func (s *RedisTicketStore) GenerateTicket(ctx context.Context, userID uint) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	ticket := hex.EncodeToString(buf)

	userIDStr := strconv.FormatUint(uint64(userID), 10)
	if err := s.redisClient.Set(ctx, ticketKeyPrefix+ticket, userIDStr, ticketTTL).Err(); err != nil {
		return "", fmt.Errorf("%w: %v", ErrTicketStore, err)
	}
	return ticket, nil
}

func (s *RedisTicketStore) ConsumeTicket(ctx context.Context, ticket string) (uint, error) {
	val, err := s.redisClient.GetDel(ctx, ticketKeyPrefix+ticket).Result()
	if errors.Is(err, redis.Nil) {
		return 0, ErrInvalidTicket
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrTicketStore, err)
	}

	parsedID, err := strconv.ParseUint(val, 10, strconv.IntSize)
	if err != nil || parsedID == 0 {
		return 0, ErrInvalidTicket
	}
	return uint(parsedID), nil
}
