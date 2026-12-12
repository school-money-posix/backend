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
