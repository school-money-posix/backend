package wallet

import (
	"context"
	"errors"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

var ErrNoExternalAccount = errors.New("external account is not set")

type WalletRepository interface {
	Get(ctx context.Context, userID int64) (*model.Account, error)
	Deposit(ctx context.Context, userID, amount int64, title, details string) (*model.Transfer, error)
	TransferToExternalAccount(ctx context.Context, userID, amount int64, title string) (*model.Transfer, error)
	ListTransactions(ctx context.Context, userID int64, direction ledger.Direction, limit, offset int) (*Transactions, error)
}

type Transactions struct {
	AccountID int64
	Items     []model.Transfer
	Total     int64
}

type walletRepository struct {
	db *gorm.DB
}

func NewWalletRepository(db *gorm.DB) WalletRepository {
	return &walletRepository{db: db}
}
