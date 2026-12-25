package report

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"
	_ "time/tzdata"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewReportRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

type ClassReport struct {
	Name, School, Treasurer                              string
	ChildrenCount                                        int64
	PeriodStart, GeneratedAt                             time.Time
	HasEarlierActivity                                   bool
	TotalPayments, TotalPayouts, ClosingRefunds, Balance int64
	Fundraisers                                          []ClassFundraiser
	Operations                                           []Operation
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

type ClassFundraiser struct {
	Goal                            string
	StartDate, EndDate              time.Time
	AmountPerChild, CollectedAmount int64
	Paid, ChildrenCount             int64
	Closed                          bool
}

func schoolYearStart(now time.Time) time.Time {
	year := now.Year()
	if now.Month() < time.September {
		year--
	}
	return time.Date(year, time.September, 1, 0, 0, 0, 0, now.Location())
}

func (r *Repository) Class(ctx context.Context, id, userID int64, now time.Time) (*ClassReport, error) {
	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		return nil, err
	}
	now = now.In(warsaw)
	var result ClassReport
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		c, err := class.NewClassRepository(tx).GetForUser(ctx, id, userID)
		if err != nil {
			return err
		}
		result = ClassReport{
			Name: c.Name, School: c.School, Treasurer: c.Treasurer.FirstName + " " + c.Treasurer.LastName,
			ChildrenCount: c.ChildrenCount,
			PeriodStart:   schoolYearStart(now), GeneratedAt: now,
		}
		return result.loadFundraisers(ctx, fundraiser.NewFundraiserRepository(tx), id)
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *ClassReport) loadFundraisers(ctx context.Context, repo fundraiser.FundraiserRepository, classID int64) error {
	list, err := repo.ListForClassSince(ctx, classID, r.PeriodStart)
	if err != nil {
		return err
	}
	for _, f := range list {
		children, err := repo.ListChildren(ctx, f.ID)
		if err != nil {
			return err
		}
		var paid int64
		for _, child := range children {
			if fundraisermodel.PaidInFull(child.PaidAmount, f.AmountPerChild) {
				paid++
			}
		}
		r.Fundraisers = append(r.Fundraisers, ClassFundraiser{
			Goal: f.Goal, StartDate: f.StartDate, EndDate: f.EndDate,
			AmountPerChild: f.AmountPerChild, CollectedAmount: f.CollectedAmount,
			Paid: paid, ChildrenCount: f.ChildrenCount, Closed: f.ClosedAt != nil,
		})
		r.TotalPayments += f.CollectedAmount
		r.TotalPayouts += f.PaidOutAmount
		r.Balance += f.Account.Balance
		if err := r.loadOperations(ctx, repo, f.ID, f.Goal); err != nil {
			return err
		}
	}
	slices.SortFunc(r.Operations, newestFirst)
	r.Operations = r.Operations[:min(10, len(r.Operations))]
	return nil
}

// Check every transfer before grouping closing refunds and keeping only the latest rows.
func (r *ClassReport) recordTransfer(transfer model.Transfer, amount int64) Operation {
	if transfer.CreatedAt.Before(r.PeriodStart) {
		r.HasEarlierActivity = true
	}
	return Operation{At: transfer.CreatedAt, transferID: transfer.ID, Amount: amount}
}

func (r *ClassReport) loadOperations(ctx context.Context, repo fundraiser.FundraiserRepository, id int64, goal string) error {
	payments, err := repo.ListPayments(ctx, id)
	if err != nil {
		return err
	}
	// Each fundraiser has at most one closing, even if several have the same goal.
	var closing Operation
	for _, p := range payments {
		op := r.recordTransfer(p.Transfer, p.Amount)
		if !p.IsClosingRefund {
			op.Description = p.Transfer.Details + " · " + goal
			r.Operations = append(r.Operations, op)
			continue
		}
		if newestFirst(op, closing) < 0 {
			closing.At, closing.transferID = op.At, op.transferID
		}
		closing.Amount += op.Amount
	}
	if closing.Amount != 0 {
		r.ClosingRefunds -= closing.Amount
		closing.Description = "Closing refunds · " + goal
		r.Operations = append(r.Operations, closing)
	}
	payouts, err := repo.ListPayouts(ctx, id)
	if err != nil {
		return err
	}
	for _, p := range payouts {
		op := r.recordTransfer(p.Transfer, -p.Amount)
		kind := "Payout: "
		if p.Amount < 0 {
			kind = "Return: "
		}
		op.Description = kind + p.Transfer.Details + " · " + goal
		r.Operations = append(r.Operations, op)
	}
	return nil
}
