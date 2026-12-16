package class

import (
	"context"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

type ClassRepository interface {
	Create(ctx context.Context, treasurerID int64, c model.Class) (*model.Class, error)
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
