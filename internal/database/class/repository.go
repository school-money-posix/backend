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
	ListJoinRequests(ctx context.Context, classID int64) ([]model.ClassMembership, error)
	ApproveJoinRequest(ctx context.Context, classID, childID int64) error
	RejectJoinRequest(ctx context.Context, classID, childID int64) error
	ListChildren(ctx context.Context, classID int64) ([]model.ClassMembership, error)
	RemoveChild(ctx context.Context, classID, childID int64) error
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
