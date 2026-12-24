package wallet

import (
	"context"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *walletRepository) Get(ctx context.Context, userID int64) (*model.Account, error) {
	accountID, err := r.accountID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return ledger.New(r.db).GetAccount(ctx, accountID)
}

func (r *walletRepository) Deposit(ctx context.Context, userID, amount int64, title, details string) (*model.Transfer, error) {
	accountID, err := r.accountID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return ledger.New(r.db).Deposit(ctx, accountID, amount, title, ledger.WithDetails(details))
}

func (r *walletRepository) TransferToExternalAccount(ctx context.Context, userID, amount int64, title string) (*model.Transfer, error) {
	user, err := gorm.G[model.User](r.db).
		Where("id = ?", userID).
		First(ctx)
	if err != nil {
		return nil, err
	}
	if user.ExternalIBAN == nil {
		return nil, ErrNoExternalAccount
	}

	accountID, err := r.accountID(ctx, userID)
	if err != nil {
		return nil, err
	}
	maskedIBAN := util.MaskIBAN(*user.ExternalIBAN)
	return ledger.New(r.db).Withdraw(ctx, accountID, amount, title, ledger.WithDetails(maskedIBAN))
}

func (r *walletRepository) ListTransactions(ctx context.Context, userID int64, direction ledger.Direction, limit, offset int) (*Transactions, error) {
	accountID, err := r.accountID(ctx, userID)
	if err != nil {
		return nil, err
	}
	items, total, err := ledger.New(r.db).ListTransfers(ctx, accountID, direction, limit, offset)
	if err != nil {
		return nil, err
	}
	return &Transactions{AccountID: accountID, Items: items, Total: total}, nil
}

// accountID returns the ledger account of the user's wallet and opens it on first use.
func (r *walletRepository) accountID(ctx context.Context, userID int64) (int64, error) {
	u, err := gorm.G[model.User](r.db).Where("id = ?", userID).First(ctx)
	if err != nil {
		return 0, err
	}
	if u.WalletAccountID != nil {
		return *u.WalletAccountID, nil
	}

	var accountID int64
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := gorm.G[model.User](tx, clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("id = ?", userID).First(ctx)
		if err != nil {
			return err
		}
		if locked.WalletAccountID != nil {
			accountID = *locked.WalletAccountID
			return nil
		}

		account, err := ledger.New(tx).CreateAccount(ctx)
		if err != nil {
			return err
		}
		if _, err := gorm.G[model.User](tx).Where("id = ?", userID).Update(ctx, "wallet_account_id", account.ID); err != nil {
			return err
		}
		accountID = account.ID
		return nil
	})
	return accountID, err
}
