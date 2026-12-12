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
	EnsureExternalAccount(ctx context.Context) (*model.Account, error)
	Transfer(ctx context.Context, params TransferParams) (*model.Transfer, error)
	Deposit(ctx context.Context, accountID, amount int64, title string) (*model.Transfer, error)
	Withdraw(ctx context.Context, accountID, amount int64, title string) (*model.Transfer, error)
}

type TransferParams struct {
	FromAccountID int64
	ToAccountID   int64
	Amount        int64
	Kind          model.TransferKind
	Title         string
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
