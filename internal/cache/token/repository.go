package token

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

type RefreshTokenRepository interface {
	Create(ctx context.Context, userID int64) (string, error)
	Consume(ctx context.Context, token string) (int64, error)
	Delete(ctx context.Context, token string) error
}

type refreshTokenRepository struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewRefreshTokenRepository(rdb *redis.Client, ttl time.Duration) RefreshTokenRepository {
	return &refreshTokenRepository{
		rdb: rdb,
		ttl: ttl,
	}
}
