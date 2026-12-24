package fundraiser

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func (repo *fundraiserRepository) PreviewSurplusRefunds(ctx context.Context, id int64) ([]SurplusRefundPreview, error) {
	fundraiser, err := repo.get(ctx, id)
	if err != nil {
		return nil, err
	}
	payments, err := findPayments(ctx, repo.db, "fundraiser_id = ?", fundraiser.ID)
	if err != nil {
		return nil, err
	}
	shares := splitSurplus(fundraiser.Account.Balance, payments)

	walletIDs := make([]int64, 0, len(shares))
	for _, share := range shares {
		walletIDs = append(walletIDs, share.walletID)
	}
	payers, err := repo.usersByWallet(ctx, walletIDs)
	if err != nil {
		return nil, err
	}

	previews := make([]SurplusRefundPreview, 0, len(shares))
	for _, share := range shares {
		previews = append(previews, SurplusRefundPreview{
			Child:      share.child,
			PaidBy:     payers[share.walletID],
			PaidAmount: share.paid,
			Amount:     share.amount,
		})
	}
	return previews, nil
}

func (repo *fundraiserRepository) ListSurplusRefunds(ctx context.Context, id int64) ([]SurplusRefund, error) {
	refunds, err := gorm.G[model.FundraiserSurplusRefund](repo.db).
		Preload("Child", nil).
		Preload("Transfer", nil).
		Where("fundraiser_id = ?", id).
		Order("id").
		Find(ctx)
	if err != nil {
		return nil, err
	}

	walletIDs := make([]int64, 0, len(refunds))
	for _, refund := range refunds {
		walletIDs = append(walletIDs, *refund.Transfer.ToAccountID)
	}
	payers, err := repo.usersByWallet(ctx, walletIDs)
	if err != nil {
		return nil, err
	}

	list := make([]SurplusRefund, 0, len(refunds))
	for _, refund := range refunds {
		list = append(list, SurplusRefund{
			FundraiserSurplusRefund: refund,
			PaidBy:                  payers[*refund.Transfer.ToAccountID],
		})
	}
	return list, nil
}
