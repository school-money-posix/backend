package model

import "time"

type Account struct {
	ID        int64     `gorm:"primaryKey"`
	IBAN      string    `gorm:"type:varchar(28);not null;uniqueIndex"`
	Balance   int64     `gorm:"not null;default:0;check:chk_accounts_balance_non_negative,balance >= 0"`
	CreatedAt time.Time `gorm:"not null"`
}
