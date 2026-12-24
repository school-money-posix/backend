package fundraiser

import (
	"context"
	"errors"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

var (
	ErrChildNotInClass      = errors.New("child is not in the class of the fundraiser")
	ErrAlreadyPaid          = errors.New("child has already paid the whole amount")
	ErrOverpayment          = errors.New("amount is more than the child still has to pay")
	ErrNothingToWithdraw    = errors.New("nothing to withdraw for the child")
	ErrMoneyPaidOut         = errors.New("cannot withdraw while money is paid out of the fundraiser")
	ErrReturnExceedsPaidOut = errors.New("cannot return more than was paid out")
	ErrClosed               = errors.New("fundraiser is closed")
)

type FundraiserRepository interface {
	Create(ctx context.Context, f model.Fundraiser) (*model.Fundraiser, error)
	ListForUser(ctx context.Context, userID int64) ([]model.Fundraiser, error)
	GetForUser(ctx context.Context, id, userID int64) (*model.Fundraiser, error)
	Update(ctx context.Context, id int64, details model.Fundraiser) (*model.Fundraiser, error)
	ListChildren(ctx context.Context, id int64) ([]Child, error)
	SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error)
	Pay(ctx context.Context, params PayParams) (*PayResult, error)
	ListPayments(ctx context.Context, id int64) ([]Payment, error)
	Withdraw(ctx context.Context, params WithdrawParams) (*WithdrawResult, error)
	CreatePayout(ctx context.Context, params PayoutParams) (*model.FundraiserPayout, error)
	CreateReturn(ctx context.Context, params PayoutParams) (*model.FundraiserPayout, error)
	ListPayouts(ctx context.Context, id int64) ([]model.FundraiserPayout, error)
	PreviewSurplusRefunds(ctx context.Context, id int64) ([]SurplusRefundPreview, error)
	Close(ctx context.Context, id int64) (*model.Fundraiser, error)
	ListSurplusRefunds(ctx context.Context, id int64) ([]SurplusRefund, error)
}

type Child struct {
	model.Child
	PaidAmount int64
	HasLeft    bool
}

type PayParams struct {
	FundraiserID int64
	ChildID      int64
	PaidByID     int64
	Amount       int64
}

type Payment struct {
	model.FundraiserPayment
	PaidBy model.User
}

type PayResult struct {
	Payment
	PaidAmount int64
}

type WithdrawParams struct {
	FundraiserID int64
	ChildID      int64
	PaidByID     int64
}

type WithdrawResult struct {
	Payment
	PaidAmount int64
}

type PayoutParams struct {
	FundraiserID int64
	TreasurerID  int64
	Amount       int64
	Title        string
}

type SurplusRefundPreview struct {
	Child      model.Child
	PaidBy     model.User
	PaidAmount int64
	Amount     int64
}

type SurplusRefund struct {
	model.FundraiserSurplusRefund
	PaidBy model.User
}

type fundraiserRepository struct {
	db *gorm.DB
}

func NewFundraiserRepository(db *gorm.DB) FundraiserRepository {
	return &fundraiserRepository{db: db}
}
