package ledger

import (
	"context"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

type Ledger interface {
	CreateAccount(ctx context.Context) (*model.Account, error)
	GetAccount(ctx context.Context, id int64) (*model.Account, error)
	Transfer(ctx context.Context, params TransferParams) (*model.Transfer, error)
	Deposit(ctx context.Context, accountID, amount int64, title string, opts ...Option) (*model.Transfer, error)
	Withdraw(ctx context.Context, accountID, amount int64, title string, opts ...Option) (*model.Transfer, error)
	ListTransfers(ctx context.Context, accountID int64, direction Direction, limit, offset int) (transfers []model.Transfer, total int64, err error)
}

type Direction string

const (
	DirectionAny Direction = ""
	DirectionIn  Direction = "in"
	DirectionOut Direction = "out"
)

type TransferParams struct {
	FromAccountID int64
	ToAccountID   int64
	Amount        int64
	Kind          model.TransferKind
	Title         string
	Details       string
}

type Option func(*model.Transfer)

// WithDetails adds a second line that describes the transfer, e.g. the payment method.
func WithDetails(details string) Option {
	return func(t *model.Transfer) { t.Details = details }
}

type ledger struct {
	db      *gorm.DB
	newIBAN func() string
}

func New(db *gorm.DB) Ledger {
	return &ledger{
		db:      db,
		newIBAN: util.NewIBAN,
	}
}
