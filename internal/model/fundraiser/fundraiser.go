package fundraiser

import (
	"time"

	"school-money-posix/backend/internal/model"
)

type Status string

const (
	StatusOpen    Status = "open"
	StatusClosed  Status = "closed"
	StatusBlocked Status = "blocked"
)

type Fundraiser struct {
	ID              int64       `gorm:"primaryKey"`
	ClassID         int64       `gorm:"not null;index"`
	Class           model.Class `gorm:"constraint:OnDelete:RESTRICT"`
	Goal            string      `gorm:"not null"`
	Description     string      `gorm:"type:text;not null"`
	LogoID          *string
	StartDate       time.Time     `gorm:"type:date;not null"`
	EndDate         time.Time     `gorm:"type:date;not null;check:chk_fundraisers_dates_in_order,end_date >= start_date"`
	AmountPerChild  int64         `gorm:"not null;check:chk_fundraisers_amount_per_child_positive,amount_per_child > 0"`
	AccountID       int64         `gorm:"not null;uniqueIndex"`
	Account         model.Account `gorm:"constraint:OnDelete:RESTRICT"`
	CreatedAt       time.Time     `gorm:"not null"`
	ClosedAt        *time.Time
	ChildrenCount   int64 `gorm:"->;-:migration"`
	CollectedAmount int64 `gorm:"->;-:migration"`
	PaidOutAmount   int64 `gorm:"->;-:migration"`
	IsBlocked       bool  `gorm:"->;-:migration"`
}

func (f *Fundraiser) TargetAmount() int64 {
	return f.AmountPerChild * f.ChildrenCount
}

func (f *Fundraiser) Status() Status {
	switch {
	case f.ClosedAt != nil:
		return StatusClosed
	case f.IsBlocked:
		return StatusBlocked
	default:
		return StatusOpen
	}
}
