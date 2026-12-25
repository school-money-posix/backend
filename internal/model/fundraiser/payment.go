package fundraiser

import (
	"time"

	"school-money-posix/backend/internal/model"
)

type Payment struct {
	ID              int64          `gorm:"primaryKey"`
	FundraiserID    int64          `gorm:"not null;index:idx_fundraiser_payments_child,priority:1"`
	Fundraiser      Fundraiser     `gorm:"constraint:OnDelete:RESTRICT"`
	ChildID         int64          `gorm:"not null;index:idx_fundraiser_payments_child,priority:2"`
	Child           model.Child    `gorm:"constraint:OnDelete:RESTRICT"`
	TransferID      int64          `gorm:"not null;uniqueIndex"`
	Transfer        model.Transfer `gorm:"constraint:OnDelete:RESTRICT"`
	Amount          int64          `gorm:"not null;check:chk_fundraiser_payments_amount_not_zero,amount <> 0"`
	IsClosingRefund bool           `gorm:"not null;default:false"`
	CreatedAt       time.Time      `gorm:"not null"`
}

func (Payment) TableName() string {
	return "fundraiser_payments"
}

type PaymentStatus string // @name fundraisers.PaymentStatus

const (
	PaymentStatusUnpaid  PaymentStatus = "unpaid"
	PaymentStatusPartial PaymentStatus = "partial"
	PaymentStatusPaid    PaymentStatus = "paid"
)

func PaymentStatusFor(paidAmount, amountPerChild int64) PaymentStatus {
	switch {
	case PaidInFull(paidAmount, amountPerChild):
		return PaymentStatusPaid
	case paidAmount > 0:
		return PaymentStatusPartial
	default:
		return PaymentStatusUnpaid
	}
}

// PaidInFull also covers children who paid before the amount was lowered.
func PaidInFull(paidAmount, amountPerChild int64) bool {
	return paidAmount >= amountPerChild
}

func (p *Payment) PayerWalletID() int64 {
	if p.Amount > 0 {
		return *p.Transfer.FromAccountID
	}
	return *p.Transfer.ToAccountID
}
