package user

import (
	"context"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func (r *userRepository) Create(ctx context.Context, params CreateUserParams) (*model.User, error) {
	role := params.Role
	if role == "" {
		role = model.RoleUser
	}

	user := model.User{
		FirstName:    params.FirstName,
		LastName:     params.LastName,
		Email:        util.NormalizeEmail(params.Email),
		PasswordHash: params.PasswordHash,
		Role:         role,
	}
	if err := gorm.G[model.User](r.db).Create(ctx, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	user, err := gorm.G[model.User](r.db).Where("email = ?", util.NormalizeEmail(email)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) GetByID(ctx context.Context, id int64) (*model.User, error) {
	user, err := gorm.G[model.User](r.db).Where("id = ?", id).First(ctx)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *userRepository) SetRole(ctx context.Context, id int64, role model.Role) error {
	_, err := gorm.G[model.User](r.db).Where("id = ?", id).Update(ctx, "role", role)
	return err
}

func (r *userRepository) SetAvatarID(ctx context.Context, id int64, avatarID string) error {
	_, err := gorm.G[model.User](r.db).Where("id = ?", id).Update(ctx, "avatar_id", avatarID)
	return err
}
