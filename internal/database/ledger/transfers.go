package ledger

import (
	"context"
	"fmt"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (l *ledger) Transfer(ctx context.Context, params TransferParams) (*model.Transfer, error) {
	return l.move(ctx, params, false)
}

func (l *ledger) Deposit(ctx context.Context, accountID, amount int64, title string) (*model.Transfer, error) {
	externalID, err := l.externalAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return l.move(ctx, TransferParams{
		FromAccountID: externalID,
		ToAccountID:   accountID,
		Amount:        amount,
		Kind:          model.TransferKindDeposit,
		Title:         title,
	}, true)
}

func (l *ledger) Withdraw(ctx context.Context, accountID, amount int64, title string) (*model.Transfer, error) {
	externalID, err := l.externalAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return l.move(ctx, TransferParams{
		FromAccountID: accountID,
		ToAccountID:   externalID,
		Amount:        amount,
		Kind:          model.TransferKindWithdrawal,
		Title:         title,
	}, true)
}

func (l *ledger) externalAccountID(ctx context.Context, counterpartyID int64) (int64, error) {
	external, err := gorm.G[model.Account](l.db).Select("id").Where("kind = ?", model.AccountKindExternal).First(ctx)
	if err != nil {
		return 0, fmt.Errorf("find external account: %w", err)
	}
	if external.ID == counterpartyID {
		return 0, ErrExternalAccount
	}
	return external.ID, nil
}

func (l *ledger) move(ctx context.Context, params TransferParams, allowExternal bool) (*model.Transfer, error) {
	if params.Amount <= 0 {
		return nil, ErrInvalidAmount
	}
	if params.FromAccountID == params.ToAccountID {
		return nil, ErrSameAccount
	}

	transfer := model.Transfer{
		FromAccountID: params.FromAccountID,
		ToAccountID:   params.ToAccountID,
		Amount:        params.Amount,
		Kind:          params.Kind,
		Title:         params.Title,
	}
	err := l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		from, to, err := lockAccounts(ctx, tx, params.FromAccountID, params.ToAccountID)
		if err != nil {
			return err
		}
		if !allowExternal && (from.Kind == model.AccountKindExternal || to.Kind == model.AccountKindExternal) {
			return ErrExternalAccount
		}
		if from.Kind != model.AccountKindExternal && from.Balance < params.Amount {
			return ErrInsufficientFunds
		}

		if err := addToBalance(ctx, tx, from.ID, -params.Amount); err != nil {
			return err
		}
		if err := addToBalance(ctx, tx, to.ID, params.Amount); err != nil {
			return err
		}
		return gorm.G[model.Transfer](tx).Create(ctx, &transfer)
	})
	if err != nil {
		return nil, err
	}
	return &transfer, nil
}

func lockAccounts(ctx context.Context, tx *gorm.DB, fromID, toID int64) (from, to model.Account, err error) {
	accounts, err := gorm.G[model.Account](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("id IN ?", []int64{fromID, toID}).
		Order("id").
		Find(ctx)
	if err != nil {
		return from, to, err
	}
	if len(accounts) != 2 {
		return from, to, gorm.ErrRecordNotFound
	}
	if accounts[0].ID == fromID {
		return accounts[0], accounts[1], nil
	}
	return accounts[1], accounts[0], nil
}

func addToBalance(ctx context.Context, tx *gorm.DB, accountID, delta int64) error {
	_, err := gorm.G[model.Account](tx).Where("id = ?", accountID).Update(ctx, "balance", gorm.Expr("balance + ?", delta))
	return err
}
