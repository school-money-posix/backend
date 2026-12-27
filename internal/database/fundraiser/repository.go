package fundraiser

import (
	"context"
	"errors"
	"time"

	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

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
	ErrBlocked              = errors.New("fundraiser is blocked")
)

type FundraiserRepository interface {
	Create(ctx context.Context, f fundraisermodel.Fundraiser) (*fundraisermodel.Fundraiser, error)
	ListForUser(ctx context.Context, userID int64) ([]fundraisermodel.Fundraiser, error)
	ListForClassSince(ctx context.Context, classID int64, since time.Time) ([]fundraisermodel.Fundraiser, error)
	GetForUser(ctx context.Context, id, userID int64) (*fundraisermodel.Fundraiser, error)
	Update(ctx context.Context, id int64, details fundraisermodel.Fundraiser) (*fundraisermodel.Fundraiser, error)
	ListChildren(ctx context.Context, id int64) ([]Child, error)
	SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error)
	Pay(ctx context.Context, params PayParams) (*PayResult, error)
	ListPayments(ctx context.Context, id int64) ([]PaymentWithPayer, error)
	ListPaymentsForChild(ctx context.Context, childID int64, fundraiserIDs []int64) ([]PaymentWithPayer, error)
	Withdraw(ctx context.Context, params WithdrawParams) (*WithdrawResult, error)
	CreatePayout(ctx context.Context, params PayoutParams) (*fundraisermodel.Payout, error)
	CreateReturn(ctx context.Context, params PayoutParams) (*fundraisermodel.Payout, error)
	ListPayouts(ctx context.Context, id int64) ([]fundraisermodel.Payout, error)
	PreviewClosingRefunds(ctx context.Context, id int64) ([]ClosingRefundPreview, error)
	Close(ctx context.Context, id int64) (*fundraisermodel.Fundraiser, error)
	CreateInvoice(ctx context.Context, invoice fundraisermodel.Invoice) (*fundraisermodel.Invoice, error)
	ListInvoices(ctx context.Context, fundraiserID int64) ([]fundraisermodel.Invoice, error)
	GetInvoice(ctx context.Context, fundraiserID, invoiceID int64) (*fundraisermodel.Invoice, error)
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

type PaymentWithPayer struct {
	fundraisermodel.Payment
	PaidBy model.User
}

type PayResult struct {
	PaymentWithPayer
	PaidAmount int64
}

type WithdrawParams struct {
	FundraiserID int64
	ChildID      int64
	PaidByID     int64
}

type WithdrawResult struct {
	PaymentWithPayer
	PaidAmount int64
}

type PayoutParams struct {
	FundraiserID int64
	TreasurerID  int64
	Amount       int64
	Title        string
}

type ClosingRefundPreview struct {
	Child      model.Child
	PaidBy     model.User
	PaidAmount int64
	Amount     int64
}

type fundraiserRepository struct {
	db *gorm.DB
}

func NewFundraiserRepository(db *gorm.DB) FundraiserRepository {
	return &fundraiserRepository{db: db}
}
