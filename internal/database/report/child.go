package report

import (
	"context"
	"slices"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

type ChildReport struct {
	Name, Class, School, Treasurer           string
	PeriodStart, GeneratedAt                 time.Time
	HasEarlierActivity                       bool
	TotalPayments, ClosingRefunds, AmountDue int64
	Fundraisers                              []ChildFundraiser
	Operations                               []Operation
}

type ChildFundraiser struct {
	Goal               string
	StartDate, EndDate time.Time
	AmountPerChild     int64
	Closed             bool
	Contribution
}

func (r *Repository) Child(ctx context.Context, id, userID int64, now time.Time) (*ChildReport, error) {
	var result ChildReport
	err := r.snapshot(ctx, now, func(tx *gorm.DB, now time.Time) error {
		child, err := gorm.G[model.Child](tx).
			Preload("Parents", func(q gorm.PreloadBuilder) error {
				q.Where("id = ?", userID)
				return nil
			}).
			Preload("Membership", func(q gorm.PreloadBuilder) error {
				q.Where("joined_at IS NOT NULL")
				return nil
			}).
			Preload("Membership.Class.Treasurer", nil).
			Where("id = ?", id).
			First(ctx)
		if err != nil {
			return err
		}
		parent := len(child.Parents) != 0
		m := child.Membership
		if !parent && (m == nil || m.Class.TreasurerID != userID) {
			return gorm.ErrRecordNotFound
		}
		result = ChildReport{Name: child.FirstName + " " + child.LastName, PeriodStart: schoolYearStart(now), GeneratedAt: now}
		var classID *int64
		if m != nil {
			classID = &m.ClassID
			result.Class, result.School = m.Class.Name, m.Class.School
			result.Treasurer = m.Class.Treasurer.FirstName + " " + m.Class.Treasurer.LastName
		}
		// Hidden activity must not affect the count, totals or period note.
		query := gorm.G[fundraisermodel.Fundraiser](tx).Where(fundraiser.OpenAtOrAfter(result.PeriodStart))
		if parent {
			query = query.Where(`class_id = ? OR id IN (
				SELECT fundraiser_id FROM fundraiser_payments
				WHERE child_id = ? AND NOT is_closing_refund
				GROUP BY fundraiser_id HAVING sum(amount) > 0
			)`, classID, id)
		} else {
			query = query.Where("class_id = ?", classID)
		}
		funds, err := query.
			Order("id DESC").
			Find(ctx)
		if err != nil || len(funds) == 0 {
			return err
		}
		return result.loadFundraisers(ctx, fundraiser.NewFundraiserRepository(tx), id, classID, funds)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *ChildReport) loadFundraisers(ctx context.Context, repo fundraiser.FundraiserRepository, childID int64, classID *int64, funds []fundraisermodel.Fundraiser) error {
	ids := make([]int64, 0, len(funds))
	goals := make(map[int64]string, len(funds))
	for _, f := range funds {
		ids = append(ids, f.ID)
		goals[f.ID] = f.Goal
	}
	payments, err := repo.ListPaymentsForChild(ctx, childID, ids)
	if err != nil {
		return err
	}
	paid := make(map[int64]int64, len(funds))
	for _, p := range payments {
		if p.IsClosingRefund {
			r.ClosingRefunds -= p.Amount
		} else {
			paid[p.FundraiserID] += p.Amount
		}
		if p.Transfer.CreatedAt.Before(r.PeriodStart) {
			r.HasEarlierActivity = true
		}
		r.Operations = append(r.Operations, paymentOperation(p, goals[p.FundraiserID]))
	}
	slices.SortFunc(r.Operations, newestFirst)
	for _, f := range funds {
		payable := classID != nil && *classID == f.ClassID && f.ClosedAt == nil
		row := ChildFundraiser{
			Goal: f.Goal, StartDate: f.StartDate, EndDate: f.EndDate, AmountPerChild: f.AmountPerChild, Closed: f.ClosedAt != nil,
			Contribution: contribution(paid[f.ID], f.AmountPerChild, payable),
		}
		r.Fundraisers = append(r.Fundraisers, row)
		r.TotalPayments += row.PaidAmount
		r.AmountDue += row.AmountDue
	}
	return nil
}
