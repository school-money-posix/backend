package fundraiser

import (
	"context"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func (repo *fundraiserRepository) CreatePayout(ctx context.Context, params PayoutParams) (*model.FundraiserPayout, error) {
	var payout model.FundraiserPayout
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

func (repo *fundraiserRepository) CreateReturn(ctx context.Context, params PayoutParams) (*model.FundraiserPayout, error) {
	var returned model.FundraiserPayout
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

func (repo *fundraiserRepository) ListPayouts(ctx context.Context, id int64) ([]model.FundraiserPayout, error) {
	return gorm.G[model.FundraiserPayout](repo.db).
		Preload("Transfer", nil).
		Where("fundraiser_id = ?", id).
		Order("id DESC").
		Find(ctx)
}

func recordPayout(ctx context.Context, tx *gorm.DB, fundraiserID, amount int64, transferParams ledger.TransferParams) (model.FundraiserPayout, error) {
	transfer, err := ledger.New(tx).Transfer(ctx, transferParams)
	if err != nil {
		return model.FundraiserPayout{}, err
	}
	payout := model.FundraiserPayout{
		FundraiserID: fundraiserID,
		TransferID:   transfer.ID,
		Amount:       amount,
	}
	if err := gorm.G[model.FundraiserPayout](tx).Create(ctx, &payout); err != nil {
		return model.FundraiserPayout{}, err
	}
	payout.Transfer = *transfer
	return payout, nil
}

func paidOutOf(tx *gorm.DB, fundraiserID int64) (int64, error) {
	var paidOut int64
	err := tx.
		Model(&model.FundraiserPayout{}).
		Select("coalesce(sum(amount), 0)").
		Where("fundraiser_id = ?", fundraiserID).
		Scan(&paidOut).
		Error
	return paidOut, err
}
