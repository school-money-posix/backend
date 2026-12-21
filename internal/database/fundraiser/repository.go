package fundraiser

import (
	"context"
	"errors"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

var (
	ErrAmountPerChildLocked = errors.New("amount per child cannot change after the first payment")
	ErrChildNotInClass      = errors.New("child is not in the class of the fundraiser")
	ErrAlreadyPaid          = errors.New("child has already paid the whole amount")
)

type FundraiserRepository interface {
	Create(ctx context.Context, f model.Fundraiser) (*model.Fundraiser, error)
	ListForUser(ctx context.Context, userID int64) ([]model.Fundraiser, error)
	GetForUser(ctx context.Context, id, userID int64) (*model.Fundraiser, error)
	Update(ctx context.Context, id int64, details model.Fundraiser) (*model.Fundraiser, error)
	ListChildren(ctx context.Context, id int64) ([]Child, error)
	SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error)
	Pay(ctx context.Context, params PayParams) (*Payment, error)
	ListPayments(ctx context.Context, id int64) ([]model.FundraiserPayment, error)
}

type Child struct {
	model.Child
	PaidAmount int64
}

type PayParams struct {
	FundraiserID int64
	ChildID      int64
	PaidByID     int64
	Amount       int64
}

type Payment struct {
	model.FundraiserPayment
	Change     int64
	PaidAmount int64
}

type fundraiserRepository struct {
	db *gorm.DB
}

func NewFundraiserRepository(db *gorm.DB) FundraiserRepository {
	return &fundraiserRepository{db: db}
}
