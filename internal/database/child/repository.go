package child

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type ChildRepository interface {
	// Create stores the Child and makes parentID its first Parent. The returned Child has its Parents loaded.
	Create(ctx context.Context, parentID int64, c model.Child) (*model.Child, error)
	// ListByParent returns the Children of a User, oldest record first, without their Parents.
	ListByParent(ctx context.Context, parentID int64) ([]model.Child, error)
	// GetForParent returns the Child with its Parents, or gorm.ErrRecordNotFound when it does
	// not exist or parentID is not one of its Parents.
	GetForParent(ctx context.Context, id, parentID int64) (*model.Child, error)
	// SetDetails saves the names and birth date from details, or returns gorm.ErrRecordNotFound
	// when the Child is gone.
	SetDetails(ctx context.Context, id int64, details model.Child) error
	// Delete removes the Child with its Parent links and returns its avatar id, or
	// gorm.ErrRecordNotFound when it is gone.
	Delete(ctx context.Context, id int64) (*string, error)
	// AddParent links userID to the Child as another Parent. It returns gorm.ErrDuplicatedKey when
	// the User already is a Parent and gorm.ErrForeignKeyViolated when the Child or the User is gone.
	AddParent(ctx context.Context, childID, userID int64) error
	// SetAvatarID stores the avatar id (nil clears it) and returns the previous one, or
	// gorm.ErrRecordNotFound when the Child is gone.
	SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error)
}

type childRepository struct {
	db *gorm.DB
}

func NewChildRepository(db *gorm.DB) ChildRepository {
	return &childRepository{db: db}
}
