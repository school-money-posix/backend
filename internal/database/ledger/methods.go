package ledger

import (
	"context"
	"errors"
	"fmt"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxIBANAttempts = 5

var errIBANCollisions = fmt.Errorf("no unique iban after %d attempts", maxIBANAttempts)

func (l *ledger) CreateAccount(ctx context.Context) (*model.Account, error) {
	for range maxIBANAttempts {
		account, inserted, err := l.insertAccount(ctx, model.AccountKindStandard)
		if err != nil {
			return nil, err
		}
		if inserted {
			return account, nil
		}
	}
	return nil, errIBANCollisions
}

func (l *ledger) GetAccount(ctx context.Context, id int64) (*model.Account, error) {
	account, err := gorm.G[model.Account](l.db).Where("id = ?", id).First(ctx)
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func (l *ledger) EnsureExternalAccount(ctx context.Context) (*model.Account, error) {
	for range maxIBANAttempts {
		account, inserted, err := l.insertAccount(ctx, model.AccountKindExternal)
		if err != nil {
			return nil, err
		}
		if inserted {
			return account, nil
		}

		existing, err := gorm.G[model.Account](l.db).Where("kind = ?", model.AccountKindExternal).First(ctx)
		if err == nil {
			return &existing, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	return nil, errIBANCollisions
}

func (l *ledger) insertAccount(ctx context.Context, kind model.AccountKind) (*model.Account, bool, error) {
	account := model.Account{
		IBAN: l.newIBAN(),
		Kind: kind,
	}
	result := gorm.WithResult()
	if err := gorm.G[model.Account](l.db, clause.OnConflict{DoNothing: true}, result).Create(ctx, &account); err != nil {
		return nil, false, err
	}
	return &account, result.RowsAffected == 1, nil
}
