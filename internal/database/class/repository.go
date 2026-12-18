package class

import (
	"context"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

type ClassRepository interface {
	Create(ctx context.Context, treasurerID int64, c model.Class) (*model.Class, error)
	ListForUser(ctx context.Context, userID int64) ([]model.Class, error)
	GetForUser(ctx context.Context, id, userID int64) (*model.Class, error)
	RegenerateAccessCode(ctx context.Context, id int64) (*model.Class, error)
	Join(ctx context.Context, childID, requestedByID int64, accessCode string) (*model.ClassMembership, error)
}

type classRepository struct {
	db            *gorm.DB
	newAccessCode func() string
}

func NewClassRepository(db *gorm.DB) ClassRepository {
	return &classRepository{
		db:            db,
		newAccessCode: util.NewAccessCode,
	}
}
