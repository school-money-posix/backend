package ledger

import (
	"context"
	"database/sql"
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

func (l *ledger) ListTransfers(ctx context.Context, accountID int64, direction Direction, limit, offset int) ([]model.Transfer, int64, error) {
	involved := direction.condition()
	id := sql.Named("id", accountID)

	var total int64
	if err := l.db.WithContext(ctx).Model(&model.Transfer{}).Where(involved, id).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	transfers, err := gorm.G[model.Transfer](l.db).
		Where(involved, id).
		Order("id DESC").
		Limit(limit).
		Offset(offset).
		Find(ctx)
	if err != nil {
		return nil, 0, err
	}
	return transfers, total, nil
}

func (d Direction) condition() string {
	switch d {
	case DirectionIn:
		return "to_account_id = @id"
	case DirectionOut:
		return "from_account_id = @id"
	default:
		return "from_account_id = @id OR to_account_id = @id"
	}
}
