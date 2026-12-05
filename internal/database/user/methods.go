package user

import (
	"context"
	"strings"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func (r *userRepository) Create(ctx context.Context, params CreateUserParams) (*model.User, error) {
	user := model.User{
		FirstName:    params.FirstName,
		LastName:     params.LastName,
		Email:        normalizeEmail(params.Email),
		PasswordHash: params.PasswordHash,
	}
	if err := gorm.G[model.User](r.db).Create(ctx, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	user, err := gorm.G[model.User](r.db).Where("email = ?", normalizeEmail(email)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
