package token

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

const refreshTokenKeyPrefix = "refresh_token:"

func (r *refreshTokenRepository) Create(ctx context.Context, userID int64) (string, error) {
	token := rand.Text()
	if err := r.rdb.Set(ctx, refreshTokenKey(token), userID, r.ttl).Err(); err != nil {
		return "", err
	}
	return token, nil
}

func (r *refreshTokenRepository) Consume(ctx context.Context, token string) (int64, error) {
	return r.rdb.GetDel(ctx, refreshTokenKey(token)).Int64()
}

func (r *refreshTokenRepository) Delete(ctx context.Context, token string) error {
	return r.rdb.Del(ctx, refreshTokenKey(token)).Err()
}

func refreshTokenKey(token string) string {
	hash := sha256.Sum256([]byte(token))
	return refreshTokenKeyPrefix + hex.EncodeToString(hash[:])
}
