package fundraiser

import (
	"context"
	"errors"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

var ErrAmountPerChildLocked = errors.New("amount per child cannot change after the first payment")

type FundraiserRepository interface {
	Create(ctx context.Context, f model.Fundraiser) (*model.Fundraiser, error)
	ListForUser(ctx context.Context, userID int64) ([]model.Fundraiser, error)
	GetForUser(ctx context.Context, id, userID int64) (*model.Fundraiser, error)
	Update(ctx context.Context, id int64, details model.Fundraiser) (*model.Fundraiser, error)
	ListChildren(ctx context.Context, id int64) ([]Child, error)
	SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error)
}

type Child struct {
	model.Child
	PaidAmount int64
}

type fundraiserRepository struct {
	db *gorm.DB
}

func NewFundraiserRepository(db *gorm.DB) FundraiserRepository {
	return &fundraiserRepository{db: db}
}
