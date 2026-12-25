package fundraiser

import (
	"context"

	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

func (repo *fundraiserRepository) CreateInvoice(ctx context.Context, invoice fundraisermodel.Invoice) (*fundraisermodel.Invoice, error) {
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockOpenFundraiser(ctx, tx, invoice.FundraiserID); err != nil {
			return err
		}
		return gorm.G[fundraisermodel.Invoice](tx).Create(ctx, &invoice)
	})
	if err != nil {
		return nil, err
	}
	return &invoice, nil
}

func (repo *fundraiserRepository) ListInvoices(ctx context.Context, fundraiserID int64) ([]fundraisermodel.Invoice, error) {
	return gorm.G[fundraisermodel.Invoice](repo.db).
		Where("fundraiser_id = ?", fundraiserID).
		Order("id DESC").
		Find(ctx)
}

func (repo *fundraiserRepository) GetInvoice(ctx context.Context, fundraiserID, invoiceID int64) (*fundraisermodel.Invoice, error) {
	invoice, err := gorm.G[fundraisermodel.Invoice](repo.db).
		Where("id = ? AND fundraiser_id = ?", invoiceID, fundraiserID).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &invoice, nil
}
