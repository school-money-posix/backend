package model

import "time"

type FundraiserPayment struct {
	ID           int64      `gorm:"primaryKey"`
	FundraiserID int64      `gorm:"not null;index:idx_fundraiser_payments_child,priority:1"`
	Fundraiser   Fundraiser `gorm:"constraint:OnDelete:RESTRICT"`
	ChildID      int64      `gorm:"not null;index:idx_fundraiser_payments_child,priority:2"`
	Child        Child      `gorm:"constraint:OnDelete:RESTRICT"`
	TransferID   int64      `gorm:"not null;uniqueIndex"`
	Transfer     Transfer   `gorm:"constraint:OnDelete:RESTRICT"`
	Amount       int64      `gorm:"not null;check:chk_fundraiser_payments_amount_not_zero,amount <> 0"`
	CreatedAt    time.Time  `gorm:"not null"`
}

func (p *FundraiserPayment) PayerWalletID() int64 {
	if p.Amount > 0 {
		return *p.Transfer.FromAccountID
	}
	return *p.Transfer.ToAccountID
}
