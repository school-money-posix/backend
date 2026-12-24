package user

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type UserRepository interface {
	Create(ctx context.Context, params CreateUserParams) (*model.User, error)
	GetByEmail(ctx context.Context, email string) (*model.User, error)
	GetByID(ctx context.Context, id int64) (*model.User, error)
	SetRole(ctx context.Context, id int64, role model.Role) error
	SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error)
	UpdateProfile(ctx context.Context, id int64, params UpdateProfileParams) (*model.User, error)
	SetPasswordHash(ctx context.Context, id int64, passwordHash string) error
	SetExternalIBAN(ctx context.Context, id int64, iban string) (*model.User, error)
}

type userRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{
		db: db,
	}
}

type CreateUserParams struct {
	FirstName    string
	LastName     string
	Email        string
	PasswordHash string
	Role         model.Role
}

type UpdateProfileParams struct {
	FirstName string
	LastName  string
	Email     string
}
