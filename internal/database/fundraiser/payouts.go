package fundraiser

import (
	"context"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (repo *fundraiserRepository) CreatePayout(ctx context.Context, params PayoutParams) (*fundraisermodel.Payout, error) {
	var payout fundraisermodel.Payout
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fundraiser, err := lockOpenFundraiser(ctx, tx, params.FundraiserID)
		if err != nil {
			return err
		}
		treasurerWallet, err := wallet.NewWalletRepository(tx).Get(ctx, params.TreasurerID)
		if err != nil {
			return err
		}

		payout, err = recordPayout(ctx, tx, fundraiser.ID, params.Amount, ledger.TransferParams{
			FromAccountID: fundraiser.AccountID,
			ToAccountID:   treasurerWallet.ID,
			Amount:        params.Amount,
			Kind:          model.TransferKindTransfer,
			Title:         fundraiser.Goal,
			Details:       params.Title,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &payout, nil
}

func (repo *fundraiserRepository) CreateReturn(ctx context.Context, params PayoutParams) (*fundraisermodel.Payout, error) {
	var returned fundraisermodel.Payout
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fundraiser, err := lockOpenFundraiser(ctx, tx, params.FundraiserID)
		if err != nil {
			return err
		}
		paidOut, err := paidOutOf(tx, fundraiser.ID)
		if err != nil {
			return err
		}
		if params.Amount > paidOut {
			return ErrReturnExceedsPaidOut
		}
		treasurerWallet, err := wallet.NewWalletRepository(tx).Get(ctx, params.TreasurerID)
		if err != nil {
			return err
		}

		returned, err = recordPayout(ctx, tx, fundraiser.ID, -params.Amount, ledger.TransferParams{
			FromAccountID: treasurerWallet.ID,
			ToAccountID:   fundraiser.AccountID,
			Amount:        params.Amount,
			Kind:          model.TransferKindTransfer,
			Title:         fundraiser.Goal,
			Details:       params.Title,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &returned, nil
}

func (repo *fundraiserRepository) ListPayouts(ctx context.Context, id int64) ([]fundraisermodel.Payout, error) {
	return gorm.G[fundraisermodel.Payout](repo.db).
		Joins(clause.Has("Transfer"), nil).
		Where("fundraiser_id = ?", id).
		Order("fundraiser_payouts.id DESC").
		Find(ctx)
}

func recordPayout(ctx context.Context, tx *gorm.DB, fundraiserID, amount int64, transferParams ledger.TransferParams) (fundraisermodel.Payout, error) {
	transfer, err := ledger.New(tx).Transfer(ctx, transferParams)
	if err != nil {
		return fundraisermodel.Payout{}, err
	}
	payout := fundraisermodel.Payout{
		FundraiserID: fundraiserID,
		TransferID:   transfer.ID,
		Amount:       amount,
	}
	if err := gorm.G[fundraisermodel.Payout](tx).Create(ctx, &payout); err != nil {
		return fundraisermodel.Payout{}, err
	}
	payout.Transfer = *transfer
	return payout, nil
}

func paidOutOf(tx *gorm.DB, fundraiserID int64) (int64, error) {
	var paidOut int64
	err := tx.
		Model(&fundraisermodel.Payout{}).
		Select("coalesce(sum(amount), 0)").
		Where("fundraiser_id = ?", fundraiserID).
		Scan(&paidOut).
		Error
	return paidOut, err
}
