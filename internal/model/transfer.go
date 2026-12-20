package model

import "time"

type TransferKind string

const (
	TransferKindTransfer   TransferKind = "transfer"
	TransferKindDeposit    TransferKind = "deposit"
	TransferKindWithdrawal TransferKind = "withdrawal"
)

type Transfer struct {
	ID            int64        `gorm:"primaryKey"`
	FromAccountID *int64       `gorm:"index;check:chk_transfers_distinct_accounts,from_account_id <> to_account_id"`
	FromAccount   *Account     `gorm:"foreignKey:FromAccountID;constraint:OnDelete:RESTRICT"`
	ToAccountID   *int64       `gorm:"index"`
	ToAccount     *Account     `gorm:"foreignKey:ToAccountID;constraint:OnDelete:RESTRICT"`
	Amount        int64        `gorm:"not null;check:chk_transfers_amount_positive,amount > 0"`
	Kind          TransferKind `gorm:"type:varchar(32);not null;check:chk_transfers_kind_matches_accounts,(from_account_id IS NULL) = (kind = 'deposit') AND (to_account_id IS NULL) = (kind = 'withdrawal')"`
	Title         string       `gorm:"type:text;not null"`
	Details       string       `gorm:"type:text;not null;default:''"`
	CreatedAt     time.Time    `gorm:"not null"`
}
