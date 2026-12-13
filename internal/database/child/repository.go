package child

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type ChildRepository interface {
	Create(ctx context.Context, parentID int64, c model.Child) (*model.Child, error)
	ListByParent(ctx context.Context, parentID int64) ([]model.Child, error)
	GetForParent(ctx context.Context, id, parentID int64) (*model.Child, error)
	SetDetails(ctx context.Context, id int64, details model.Child) error
	Delete(ctx context.Context, id int64) (*string, error)
	AddParent(ctx context.Context, childID, userID int64) error
	SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error)
}

type childRepository struct {
	db *gorm.DB
}

func NewChildRepository(db *gorm.DB) ChildRepository {
	return &childRepository{db: db}
}
