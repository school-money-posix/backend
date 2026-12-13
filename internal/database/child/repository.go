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
}

type childRepository struct {
	db *gorm.DB
}

func NewChildRepository(db *gorm.DB) ChildRepository {
	return &childRepository{db: db}
}
