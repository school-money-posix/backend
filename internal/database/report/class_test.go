package report_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

var september = time.Date(2026, 9, 8, 8, 15, 0, 0, time.UTC)

func TestClassReportIsVisibleToTheTreasurerAndParentsOfApprovedChildren(t *testing.T) {
	db := dbtest.DB(t)
	treasurer := createUser(t, db, "Anna")
	parent := createUser(t, db, "Piotr")
	pending := createUser(t, db, "Maria")
	outsider := createUser(t, db, "Ola")
	c := createClass(t, db, treasurer.ID)
	join(t, db, c, parent.ID, "Jan", true)
	join(t, db, c, pending.ID, "Ada", false)

	reports := report.NewReportRepository(db)
	for _, id := range []int64{treasurer.ID, parent.ID} {
		got, err := reports.Class(t.Context(), c.ID, id, september)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "3B" || got.School != "SP 12" || got.Treasurer != "Anna Nowak" || got.ChildrenCount != 1 {
			t.Fatalf("report for user %d = %+v, want 3B with one approved child", id, got)
		}
	}
	for _, id := range []int64{pending.ID, outsider.ID} {
		if _, err := reports.Class(t.Context(), c.ID, id, september); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("user %d got %v, want not found", id, err)
		}
	}
	if _, err := reports.Class(t.Context(), 999, treasurer.ID, september); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing class gave %v, want not found", err)
	}
}

func createUser(t *testing.T, db *gorm.DB, name string) *model.User {
	t.Helper()
	u, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{
		FirstName: name, LastName: "Nowak", Email: name + "@example.com", PasswordHash: "hash",
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func createClass(t *testing.T, db *gorm.DB, treasurerID int64) *model.Class {
	t.Helper()
	c, err := class.NewClassRepository(db).Create(t.Context(), treasurerID, model.Class{
		Name: "3B", School: "SP 12", RequiresApproval: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func join(t *testing.T, db *gorm.DB, c *model.Class, parentID int64, name string, approved bool) int64 {
	t.Helper()
	child := model.Child{FirstName: name, LastName: "Nowak", BirthDate: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC), Parents: []model.User{{ID: parentID}}}
	err := db.
		Omit("Parents.*").
		Create(&child).
		Error
	if err != nil {
		t.Fatal(err)
	}
	classes := class.NewClassRepository(db)
	if _, err := classes.Join(t.Context(), child.ID, parentID, c.AccessCode); err != nil {
		t.Fatal(err)
	}
	if approved {
		if err := classes.ApproveJoinRequest(t.Context(), c.ID, child.ID); err != nil {
			t.Fatal(err)
		}
	}
	return child.ID
}

func TestSchoolYearSelectsFundraisersButKeepsTheirWholeHistory(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	treasurer := createUser(t, db, "Anna")
	c := createClass(t, db, treasurer.ID)
	child := join(t, db, c, treasurer.ID, "Jan", true)
	if _, err := ledger.New(db).Deposit(ctx, *treasurer.WalletAccountID, 10000, "Top-up"); err != nil {
		t.Fatal(err)
	}
	// Warsaw midnight on 1 September is still 31 August in UTC.
	cutoff := time.Date(2026, 8, 31, 22, 0, 0, 0, time.UTC)
	before := cutoff.Add(-time.Second)
	funds := fundsAt(db, before)
	createFund(t, funds, c.ID, "Last year", &before)
	createFund(t, funds, c.ID, "At midnight", &cutoff)
	trip := createFund(t, funds, c.ID, "Trip", nil)
	createFund(t, funds, createClass(t, db, treasurer.ID).ID, "Other class", nil)
	pay(t, funds, trip.ID, child, treasurer.ID, 10000)
	if _, err := fundsAt(db, cutoff).CreatePayout(ctx, fundraiser.PayoutParams{
		FundraiserID: trip.ID, TreasurerID: treasurer.ID, Amount: 3000, Title: "Tickets",
	}); err != nil {
		t.Fatal(err)
	}
	if err := class.NewClassRepository(db).RemoveChild(ctx, c.ID, child); err != nil {
		t.Fatal(err)
	}

	reports := report.NewReportRepository(db)
	for _, now := range []time.Time{cutoff, september, september.AddDate(0, 5, 0)} {
		got, err := reports.Class(ctx, c.ID, treasurer.ID, now)
		if err != nil {
			t.Fatal(err)
		}
		if !got.PeriodStart.Equal(cutoff) || !got.GeneratedAt.Equal(now) || !got.HasEarlierActivity {
			t.Fatalf("wrong period or missing earlier activity at %v: %+v", now, got)
		}
		if len(got.Fundraisers) != 2 || got.Fundraisers[0].Goal != "Trip" || got.Fundraisers[1].Goal != "At midnight" || !got.Fundraisers[1].Closed {
			t.Fatalf("fundraisers = %+v, want Trip then At midnight", got.Fundraisers)
		}
		f := got.Fundraisers[0]
		if got.ChildrenCount != 0 || f.PaidInFullCount != 1 || f.ChildrenCount != 1 || f.CollectedAmount != 10000 || f.Closed {
			t.Fatalf("child who left should still count as paid in Trip: %+v", got)
		}
		if got.TotalPayments != 10000 || got.TotalPayouts != 3000 || got.Balance != 7000 || got.ClosingRefunds != 0 {
			t.Fatalf("want 100 zł in, 30 zł out, 70 zł balance: %+v", got)
		}
		ops := got.Operations
		if len(ops) != 2 || ops[0].Description != "Payout: Tickets · Trip" || ops[0].Amount != -3000 || !ops[1].At.Equal(before) || ops[1].Amount != 10000 {
			t.Fatalf("want September payout followed by August payment: %+v", ops)
		}
	}
}

func fundsAt(db *gorm.DB, at time.Time) fundraiser.FundraiserRepository {
	return fundraiser.NewFundraiserRepository(db.Session(&gorm.Session{NowFunc: func() time.Time { return at }}))
}

func createFund(t *testing.T, funds fundraiser.FundraiserRepository, classID int64, goal string, closedAt *time.Time) *fundraisermodel.Fundraiser {
	t.Helper()
	f, err := funds.Create(t.Context(), fundraisermodel.Fundraiser{
		ClassID: classID, Goal: goal, AmountPerChild: 10000,
		StartDate: september.AddDate(0, -2, 0), EndDate: september.AddDate(0, -1, 0), ClosedAt: closedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func pay(t *testing.T, funds fundraiser.FundraiserRepository, id, childID, userID, amount int64) {
	t.Helper()
	if _, err := funds.Pay(t.Context(), fundraiser.PayParams{
		FundraiserID: id, ChildID: childID, PaidByID: userID, Amount: amount,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestClosingRefundsAreGroupedPerFundraiserBeforeTakingTenOperations(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	treasurer := createUser(t, db, "Anna")
	c := createClass(t, db, treasurer.ID)
	if _, err := ledger.New(db).Deposit(ctx, *treasurer.WalletAccountID, 30000, "Top-up"); err != nil {
		t.Fatal(err)
	}
	at := september.Add(-time.Hour)
	funds := fundsAt(db, at)
	trip := createFund(t, funds, c.ID, "Trip", nil)
	other := createFund(t, funds, c.ID, "Trip", nil)
	createFund(t, funds, c.ID, "Empty", &at)
	for i := 1; i <= 12; i++ {
		child := join(t, db, c, treasurer.ID, fmt.Sprintf("Child%d", i), true)
		pay(t, funds, trip.ID, child, treasurer.ID, 1000)
		if i == 1 {
			pay(t, funds, other.ID, child, treasurer.ID, 500)
		}
	}
	closeAt(t, db, trip.ID, at.Add(time.Minute))
	got, err := report.NewReportRepository(db).Class(ctx, c.ID, treasurer.ID, september)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Operations) != 10 || got.Operations[0].Amount != -12000 {
		t.Fatalf("want one row for all 12 refunds followed by nine payments: %+v", got.Operations)
	}
	for i, op := range got.Operations[1:] {
		want := fmt.Sprintf("Payment for Child%d Nowak · Trip", 12-i)
		if op.Description != want || op.Amount != 1000 {
			t.Fatalf("operation %d = %+v, want %s in descending transfer ID order", i+1, op, want)
		}
	}

	// Close the other trip last, but give its transfers an earlier time.
	closeAt(t, db, other.ID, at)
	got, err = report.NewReportRepository(db).Class(ctx, c.ID, treasurer.ID, september)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalPayments != 12500 || got.ClosingRefunds != 12500 || got.Balance != 0 || got.HasEarlierActivity {
		t.Fatalf("want 125 zł collected and returned this year: %+v", got)
	}
	ops := got.Operations
	if len(ops) != 10 || ops[0].Amount != -12000 || ops[1].Amount != -500 || ops[0].Description != "Closing refunds · Trip" || ops[1].Description != ops[0].Description {
		t.Fatalf("want ten rows starting with two separate closings: %+v", ops)
	}
}

func closeAt(t *testing.T, db *gorm.DB, id int64, at time.Time) {
	t.Helper()
	if _, err := fundsAt(db, at).Close(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	err := db.
		Model(&fundraisermodel.Fundraiser{ID: id}).
		Update("closed_at", at).
		Error
	if err != nil {
		t.Fatal(err)
	}
}

func TestOperationsShowMoneyMovingInAndOutOfTheFundraiser(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t).Session(&gorm.Session{NowFunc: func() time.Time { return september }})
	treasurer := createUser(t, db, "Anna")
	c := createClass(t, db, treasurer.ID)
	jan := join(t, db, c, treasurer.ID, "Jan", true)
	ola := join(t, db, c, treasurer.ID, "Ola", true)
	if _, err := ledger.New(db).Deposit(ctx, *treasurer.WalletAccountID, 10000, "Top-up"); err != nil {
		t.Fatal(err)
	}
	funds := fundraiser.NewFundraiserRepository(db)
	trip := createFund(t, funds, c.ID, "Teatr", nil)
	pay(t, funds, trip.ID, jan, treasurer.ID, 500)
	if _, err := funds.Withdraw(ctx, fundraiser.WithdrawParams{FundraiserID: trip.ID, ChildID: jan, PaidByID: treasurer.ID}); err != nil {
		t.Fatal(err)
	}
	pay(t, funds, trip.ID, ola, treasurer.ID, 700)
	if err := class.NewClassRepository(db).RemoveChild(ctx, c.ID, ola); err != nil {
		t.Fatal(err)
	}
	pay(t, funds, trip.ID, jan, treasurer.ID, 10000)
	if _, err := funds.CreatePayout(ctx, fundraiser.PayoutParams{FundraiserID: trip.ID, TreasurerID: treasurer.ID, Amount: 4000, Title: "Tickets"}); err != nil {
		t.Fatal(err)
	}
	if _, err := funds.CreateReturn(ctx, fundraiser.PayoutParams{FundraiserID: trip.ID, TreasurerID: treasurer.ID, Amount: 1000, Title: "Discount"}); err != nil {
		t.Fatal(err)
	}
	closeAt(t, db, trip.ID, september)

	got, err := report.NewReportRepository(db).Class(ctx, c.ID, treasurer.ID, september)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalPayments != 10000 || got.TotalPayouts != 3000 || got.ClosingRefunds != 7000 || got.Balance != 0 {
		t.Fatalf("want 100 zł collected, 30 zł paid out, 70 zł refunded at closing: %+v", got)
	}
	want := []report.Operation{
		{Description: "Closing refunds · Teatr", Amount: -7000},
		{Description: "Return: Discount · Teatr", Amount: 1000},
		{Description: "Payout: Tickets · Teatr", Amount: -4000},
		{Description: "Payment for Jan Nowak · Teatr", Amount: 10000},
		{Description: "Refund for Ola Nowak · Teatr", Amount: -700},
		{Description: "Payment for Ola Nowak · Teatr", Amount: 700},
		{Description: "Withdrawal for Jan Nowak · Teatr", Amount: -500},
		{Description: "Payment for Jan Nowak · Teatr", Amount: 500},
	}
	if len(got.Operations) != len(want) {
		t.Fatalf("want %d operations, got %+v", len(want), got.Operations)
	}
	for i, op := range got.Operations {
		if op.Description != want[i].Description || op.Amount != want[i].Amount {
			t.Fatalf("operation %d = %+v, want %+v", i, op, want[i])
		}
	}
}
