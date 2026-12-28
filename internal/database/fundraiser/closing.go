package fundraiser

import (
	"context"
	"slices"
	"time"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func (repo *fundraiserRepository) Close(ctx context.Context, id int64) (*fundraisermodel.Fundraiser, error) {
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
		if err := lockPayerWallets(ctx, tx, payments); err != nil {
			return err
		}

		for _, refund := range splitBalance(account.Balance, payments) {
			_, err := transferBackToPayers(ctx, tx, fundraiser, refund.child, []payerAmount{refund.payer}, reasonClosing)
			if err != nil {
				return err
			}
		}
		_, err = gorm.G[fundraisermodel.Fundraiser](tx).
			Where("id = ?", fundraiser.ID).
			Update(ctx, "closed_at", time.Now())
		return err
	})
	if err != nil {
		return nil, err
	}
	return repo.get(ctx, id)
}

func (repo *fundraiserRepository) PreviewClosingRefunds(ctx context.Context, id int64) ([]ClosingRefundPreview, error) {
	fundraiser, err := repo.get(ctx, id)
	if err != nil {
		return nil, err
	}
	payments, err := findPayments(ctx, repo.db, "fundraiser_id = ?", fundraiser.ID)
	if err != nil {
		return nil, err
	}
	refunds := splitBalance(fundraiser.Account.Balance, payments)

	walletIDs := make([]int64, 0, len(refunds))
	for _, refund := range refunds {
		walletIDs = append(walletIDs, refund.payer.walletID)
	}
	payers, err := repo.usersByWallet(ctx, walletIDs)
	if err != nil {
		return nil, err
	}

	previews := make([]ClosingRefundPreview, 0, len(refunds))
	for _, refund := range refunds {
		previews = append(previews, ClosingRefundPreview{
			Child:      refund.child,
			PaidBy:     payers[refund.payer.walletID],
			PaidAmount: refund.paidAmount,
			Amount:     refund.payer.amount,
		})
	}
	return previews, nil
}

type closingRefund struct {
	child      model.Child
	payer      payerAmount
	paidAmount int64
}

func splitBalance(balance int64, payments []fundraisermodel.Payment) []closingRefund {
	var refunds []closingRefund
	var paid []int64
	for _, childPayments := range groupByChildAndPayer(payments) {
		for _, payer := range childPayments.payers {
			refunds = append(refunds, closingRefund{
				child:      childPayments.child,
				payer:      payerAmount{walletID: payer.walletID},
				paidAmount: payer.amount,
			})
			paid = append(paid, payer.amount)
		}
	}
	for position, amount := range util.SplitProportionally(balance, paid) {
		refunds[position].payer.amount = amount
	}
	return slices.DeleteFunc(refunds, func(refund closingRefund) bool {
		return refund.payer.amount == 0
	})
}
