package ledger

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (l *ledger) Transfer(ctx context.Context, params TransferParams) (*model.Transfer, error) {
	return l.move(ctx, model.Transfer{
		FromAccountID: &params.FromAccountID,
		ToAccountID:   &params.ToAccountID,
		Amount:        params.Amount,
		Kind:          params.Kind,
		Title:         params.Title,
		Details:       params.Details,
	})
}

func (l *ledger) Deposit(ctx context.Context, accountID, amount int64, title string, opts ...Option) (*model.Transfer, error) {
	return l.move(ctx, withOptions(model.Transfer{
		ToAccountID: &accountID,
		Amount:      amount,
		Kind:        model.TransferKindDeposit,
		Title:       title,
	}, opts))
}

func (l *ledger) Withdraw(ctx context.Context, accountID, amount int64, title string, opts ...Option) (*model.Transfer, error) {
	return l.move(ctx, withOptions(model.Transfer{
		FromAccountID: &accountID,
		Amount:        amount,
		Kind:          model.TransferKindWithdrawal,
		Title:         title,
	}, opts))
}

func withOptions(transfer model.Transfer, opts []Option) model.Transfer {
	for _, opt := range opts {
		opt(&transfer)
	}
	return transfer
}

func (l *ledger) move(ctx context.Context, transfer model.Transfer) (*model.Transfer, error) {
	from, to := transfer.FromAccountID, transfer.ToAccountID
	if transfer.Amount <= 0 {
		return nil, ErrInvalidAmount
	}
	if from != nil && to != nil && *from == *to {
		return nil, ErrSameAccount
	}

	err := l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		accounts, err := lockAccounts(ctx, tx, from, to)
		if err != nil {
			return err
		}

		if from != nil {
			if accounts[*from].Balance < transfer.Amount {
				return ErrInsufficientFunds
			}
			if err := addToBalance(ctx, tx, *from, -transfer.Amount); err != nil {
				return err
			}
		}
		if to != nil {
			if err := addToBalance(ctx, tx, *to, transfer.Amount); err != nil {
				return err
			}
		}
		return gorm.G[model.Transfer](tx).Create(ctx, &transfer)
	})
	if err != nil {
		return nil, err
	}
	return &transfer, nil
}

func lockAccounts(ctx context.Context, tx *gorm.DB, ids ...*int64) (map[int64]model.Account, error) {
	var want []int64
	for _, id := range ids {
		if id != nil {
			want = append(want, *id)
		}
	}
	found, err := gorm.G[model.Account](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("id IN ?", want).
		Order("id").
		Find(ctx)
	if err != nil {
		return nil, err
	}
	if len(found) != len(want) {
		return nil, gorm.ErrRecordNotFound
	}
	accounts := make(map[int64]model.Account, len(found))
	for _, account := range found {
		accounts[account.ID] = account
	}
	return accounts, nil
}

func addToBalance(ctx context.Context, tx *gorm.DB, accountID, delta int64) error {
	_, err := gorm.G[model.Account](tx).Where("id = ?", accountID).Update(ctx, "balance", gorm.Expr("balance + ?", delta))
	return err
}
