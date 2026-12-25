package report

import (
	"cmp"
	"context"
	"database/sql"
	"time"
	_ "time/tzdata"

	"school-money-posix/backend/internal/database/fundraiser"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewReportRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

type Operation struct {
	At          time.Time
	Description string
	Amount      int64
	transferID  int64
}

func newestFirst(a, b Operation) int {
	if order := b.At.Compare(a.At); order != 0 {
		return order
	}
	return cmp.Compare(b.transferID, a.transferID)
}

func schoolYearStart(now time.Time) time.Time {
	year := now.Year()
	if now.Month() < time.September {
		year--
	}
	return time.Date(year, time.September, 1, 0, 0, 0, 0, now.Location())
}

func (r *Repository) snapshot(ctx context.Context, now time.Time, read func(*gorm.DB, time.Time) error) error {
	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return read(tx, now.In(warsaw))
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

// A zero due on a payable row means fully paid. A non-payable row has no obligation.
type Contribution struct {
	PaidAmount, AmountDue int64
	Payable               bool
}

func contribution(paid, price int64, payable bool) Contribution {
	c := Contribution{PaidAmount: paid, Payable: payable}
	if payable {
		c.AmountDue = max(0, price-paid)
	}
	return c
}

func paymentOperation(p fundraiser.PaymentWithPayer, goal string) Operation {
	description := p.Transfer.Details
	if goal != "" {
		description += " · " + goal
	}
	description += " · " + p.PaidBy.FirstName + " " + p.PaidBy.LastName
	return Operation{At: p.Transfer.CreatedAt, transferID: p.Transfer.ID, Amount: p.Amount, Description: description}
}

func payoutDescription(p fundraisermodel.Payout) string {
	if p.Amount < 0 {
		return "Return: " + p.Transfer.Details
	}
	return "Payout: " + p.Transfer.Details
}
