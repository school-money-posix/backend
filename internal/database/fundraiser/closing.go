package fundraiser

import (
	"context"
	"slices"
	"time"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func (repo *fundraiserRepository) Close(ctx context.Context, id int64) (*model.Fundraiser, error) {
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fundraiser, err := lockOpenFundraiser(ctx, tx, id)
		if err != nil {
			return err
		}
		account, err := ledger.New(tx).GetAccount(ctx, fundraiser.AccountID)
		if err != nil {
			return err
		}
		payments, err := findPayments(ctx, tx, "fundraiser_id = ?", fundraiser.ID)
		if err != nil {
			return err
		}

		for _, share := range splitSurplus(account.Balance, payments) {
			if err := refundSurplus(ctx, tx, fundraiser, share); err != nil {
				return err
			}
		}
		_, err = gorm.G[model.Fundraiser](tx).
			Where("id = ?", fundraiser.ID).
			Update(ctx, "closed_at", time.Now())
		return err
	})
	if err != nil {
		return nil, err
	}
	return repo.get(ctx, id)
}

type surplusShare struct {
	child    model.Child
	walletID int64
	paid     int64
	amount   int64
}

func splitSurplus(surplus int64, payments []model.FundraiserPayment) []surplusShare {
	var shares []surplusShare
	var paid []int64
	for _, childPayments := range groupByChildAndPayer(payments) {
		for _, payer := range childPayments.payers {
			shares = append(shares, surplusShare{
				child:    childPayments.child,
				walletID: payer.walletID,
				paid:     payer.amount,
			})
			paid = append(paid, payer.amount)
		}
	}
	for position, amount := range util.SplitProportionally(surplus, paid) {
		shares[position].amount = amount
	}
	return slices.DeleteFunc(shares, func(share surplusShare) bool {
		return share.amount == 0
	})
}

func refundSurplus(ctx context.Context, tx *gorm.DB, fundraiser model.Fundraiser, share surplusShare) error {
	transfer, err := ledger.New(tx).Transfer(ctx, ledger.TransferParams{
		FromAccountID: fundraiser.AccountID,
		ToAccountID:   share.walletID,
		Amount:        share.amount,
		Kind:          model.TransferKindTransfer,
		Title:         fundraiser.Goal,
		Details:       "Surplus refund for " + share.child.FirstName + " " + share.child.LastName,
	})
	if err != nil {
		return err
	}
	return gorm.G[model.FundraiserSurplusRefund](tx).Create(ctx, &model.FundraiserSurplusRefund{
		FundraiserID: fundraiser.ID,
		ChildID:      share.child.ID,
		TransferID:   transfer.ID,
		Amount:       share.amount,
	})
}
