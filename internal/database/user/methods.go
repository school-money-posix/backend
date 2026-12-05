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
		Email:        strings.ToLower(strings.TrimSpace(params.Email)),
		PasswordHash: params.PasswordHash,
	}
	if err := gorm.G[model.User](r.db).Create(ctx, &user); err != nil {
		return nil, err
	}
	return &user, nil
}
