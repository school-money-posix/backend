package report

import (
	"context"
	"slices"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/fundraiser"

	"gorm.io/gorm"
)

type FundraiserReport struct {
	Goal, Class, School, Treasurer                       string
	GeneratedAt, StartDate, EndDate                      time.Time
	ClosedAt                                             *time.Time
	IsBlocked                                            bool
	AmountPerChild, AmountDue                            int64
	TotalPayments, TotalPayouts, ClosingRefunds, Balance int64
	Children                                             []FundraiserChild
	Operations                                           []Operation
}

type FundraiserChild struct {
	Name    string
	HasLeft bool
	Contribution
}

func (r *Repository) Fundraiser(ctx context.Context, id, userID int64, now time.Time) (*FundraiserReport, error) {
	var result FundraiserReport
	err := r.snapshot(ctx, now, func(tx *gorm.DB, now time.Time) error {
		repo := fundraiser.NewFundraiserRepository(tx)
		f, err := repo.GetForUser(ctx, id, userID)
		if err != nil {
			return err
		}
		c, err := class.NewClassRepository(tx).GetForUser(ctx, f.ClassID, userID)
		if err != nil {
			return err
		}
		result = FundraiserReport{
			Goal: f.Goal, Class: c.Name, School: c.School, Treasurer: c.Treasurer.FirstName + " " + c.Treasurer.LastName,
			GeneratedAt: now, StartDate: f.StartDate, EndDate: f.EndDate, ClosedAt: f.ClosedAt, IsBlocked: f.IsBlocked,
			AmountPerChild: f.AmountPerChild, TotalPayments: f.CollectedAmount,
			TotalPayouts: f.PaidOutAmount, Balance: f.Account.Balance,
		}
		own := make(map[int64]bool)
		for _, m := range c.Memberships {
			if m.JoinedAt != nil {
				own[m.ChildID] = true
			}
		}
		children, err := repo.ListChildren(ctx, id)
		if err != nil {
			return err
		}
		// Preserve the API's last name, first name and ID order within each group.
		var others []FundraiserChild
		for _, child := range children {
			row := FundraiserChild{
				Name: child.FirstName + " " + child.LastName, HasLeft: child.HasLeft,
				Contribution: contribution(child.PaidAmount, f.AmountPerChild, !child.HasLeft && f.ClosedAt == nil),
			}
			result.AmountDue += row.AmountDue
			if own[child.ID] {
				result.Children = append(result.Children, row)
			} else {
				others = append(others, row)
			}
		}
		result.Children = append(result.Children, others...)
		return result.loadOperations(ctx, repo, id)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *FundraiserReport) loadOperations(ctx context.Context, repo fundraiser.FundraiserRepository, id int64) error {
	payments, err := repo.ListPayments(ctx, id)
	if err != nil {
		return err
	}
	for _, p := range payments {
		if p.IsClosingRefund {
			r.ClosingRefunds -= p.Amount
		}
		r.Operations = append(r.Operations, paymentOperation(p, ""))
	}
	payouts, err := repo.ListPayouts(ctx, id)
	if err != nil {
		return err
	}
	for _, p := range payouts {
		r.Operations = append(r.Operations, Operation{
			At: p.Transfer.CreatedAt, transferID: p.Transfer.ID, Amount: -p.Amount, Description: payoutDescription(p),
		})
	}
	slices.SortFunc(r.Operations, newestFirst)
	return nil
}
