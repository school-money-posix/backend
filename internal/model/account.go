package model

import "time"

type AccountKind string

const (
	AccountKindStandard AccountKind = "standard"
	AccountKindExternal AccountKind = "external"
)

type Account struct {
	ID        int64       `gorm:"primaryKey"`
	IBAN      string      `gorm:"type:varchar(28);not null;uniqueIndex"`
	Balance   int64       `gorm:"not null;default:0;check:chk_accounts_balance_non_negative,balance >= 0 OR kind = 'external'"`
	Kind      AccountKind `gorm:"type:varchar(16);not null;default:'standard';index:idx_accounts_single_external,unique,where:kind = 'external'"`
	CreatedAt time.Time   `gorm:"not null"`
}
