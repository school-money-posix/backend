package report

import (
	"context"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

type SystemReport struct {
	PeriodStart, GeneratedAt                             time.Time
	UsersCount, ChildrenCount, FundraisersCount          int64
	TotalPayments, TotalPayouts, ClosingRefunds, Balance int64
	Classes                                              []SystemClass
}

type SystemClass struct {
	Name, School, Treasurer         string
	IsBlocked                       bool
	ChildrenCount, FundraisersCount int64
	CollectedAmount, Balance        int64
}

func (r *Repository) System(ctx context.Context, now time.Time) (*SystemReport, error) {
	var result SystemReport
	err := r.snapshot(ctx, now, func(tx *gorm.DB, now time.Time) error {
		periodStart := schoolYearStart(now)
		users, err := gorm.G[model.User](tx).Where("role = ?", model.RoleUser).Count(ctx, "*")
		if err != nil {
			return err
		}
		classes, err := gorm.G[model.Class](tx).
			Select("classes.*, (SELECT count(*) FROM class_memberships WHERE class_id = classes.id AND joined_at IS NOT NULL) AS children_count, "+class.Blocked+" AS is_blocked").
			Preload("Treasurer", nil).
			Order("school, name, id").
			Find(ctx)
		if err != nil {
			return err
		}
		funds, err := gorm.G[fundraisermodel.Fundraiser](tx).
			Select(fundraiser.WithTotals).
			Preload("Account", nil).
			Where(fundraiser.OpenAtOrAfter(periodStart)).
			Find(ctx)
		if err != nil {
			return err
		}
		result = SystemReport{
			PeriodStart: periodStart, GeneratedAt: now,
			UsersCount: users, FundraisersCount: int64(len(funds)),
		}
		result.addClasses(classes, funds)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *SystemReport) addClasses(classes []model.Class, funds []fundraisermodel.Fundraiser) {
	r.Classes = make([]SystemClass, len(classes))
	position := make(map[int64]int, len(classes))
	for i, c := range classes {
		r.Classes[i] = SystemClass{
			Name: c.Name, School: c.School, Treasurer: c.Treasurer.FirstName + " " + c.Treasurer.LastName,
			IsBlocked: c.IsBlocked, ChildrenCount: c.ChildrenCount,
		}
		position[c.ID] = i
		r.ChildrenCount += c.ChildrenCount
	}
	for _, f := range funds {
		row := &r.Classes[position[f.ClassID]]
		row.FundraisersCount++
		row.CollectedAmount += f.CollectedAmount
		row.Balance += f.Account.Balance
		r.TotalPayments += f.CollectedAmount
		r.TotalPayouts += f.PaidOutAmount
		r.Balance += f.Account.Balance
	}
	// Money that was neither paid out nor kept in the accounts went back to the payers at closing.
	r.ClosingRefunds = r.TotalPayments - r.TotalPayouts - r.Balance
}
