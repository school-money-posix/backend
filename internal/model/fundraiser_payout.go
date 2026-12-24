package model

import "time"

type FundraiserPayout struct {
	ID           int64      `gorm:"primaryKey"`
	FundraiserID int64      `gorm:"not null;index"`
	Fundraiser   Fundraiser `gorm:"constraint:OnDelete:RESTRICT"`
	TransferID   int64      `gorm:"not null;uniqueIndex"`
	Transfer     Transfer   `gorm:"constraint:OnDelete:RESTRICT"`
	Amount       int64      `gorm:"not null;check:chk_fundraiser_payouts_amount_not_zero,amount <> 0"`
	CreatedAt    time.Time  `gorm:"not null"`
}
