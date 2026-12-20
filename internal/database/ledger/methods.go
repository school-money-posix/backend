package ledger

import (
	"context"
	"fmt"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxIBANAttempts = 5

var errIBANCollisions = fmt.Errorf("no unique iban after %d attempts", maxIBANAttempts)

func (l *ledger) CreateAccount(ctx context.Context) (*model.Account, error) {
	for range maxIBANAttempts {
		account := model.Account{IBAN: l.newIBAN()}
		result := gorm.WithResult()
		if err := gorm.G[model.Account](l.db, clause.OnConflict{DoNothing: true}, result).Create(ctx, &account); err != nil {
			return nil, err
		}
		if result.RowsAffected == 1 {
			return &account, nil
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

func (l *ledger) ListTransfers(ctx context.Context, accountID int64, limit, offset int) ([]model.Transfer, int64, error) {
	const involved = "from_account_id = ? OR to_account_id = ?"

	var total int64
	if err := l.db.WithContext(ctx).Model(&model.Transfer{}).Where(involved, accountID, accountID).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	transfers, err := gorm.G[model.Transfer](l.db).
		Where(involved, accountID, accountID).
		Order("id DESC").
		Limit(limit).
		Offset(offset).
		Find(ctx)
	if err != nil {
		return nil, 0, err
	}
	return transfers, total, nil
}
