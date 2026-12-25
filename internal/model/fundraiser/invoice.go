package fundraiser

import "time"

type Invoice struct {
	ID           int64      `gorm:"primaryKey"`
	FundraiserID int64      `gorm:"not null;index"`
	Fundraiser   Fundraiser `gorm:"constraint:OnDelete:RESTRICT"`
	FileID       string     `gorm:"not null"`
	Description  string     `gorm:"type:text;not null"`
	Amount       int64      `gorm:"not null;check:chk_fundraiser_invoices_amount_positive,amount > 0"`
	Date         time.Time  `gorm:"type:date;not null"`
}

func (Invoice) TableName() string {
	return "fundraiser_invoices"
}
