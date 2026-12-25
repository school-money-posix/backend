package report_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/child"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func deposit(t *testing.T, db *gorm.DB, payer *model.User) {
	t.Helper()
	if _, err := ledger.New(db).Deposit(t.Context(), *payer.WalletAccountID, 100000, "Top-up"); err != nil {
		t.Fatal(err)
	}
}

func payout(t *testing.T, funds fundraiser.FundraiserRepository, id, treasurer, amount int64) {
	t.Helper()
	if _, err := funds.CreatePayout(t.Context(), fundraiser.PayoutParams{
		FundraiserID: id, TreasurerID: treasurer, Amount: amount, Title: "Tickets",
	}); err != nil {
		t.Fatal(err)
	}
}

func operationSum(ops []report.Operation) int64 {
	var total int64
	for _, op := range ops {
		total += op.Amount
	}
	return total
}

func TestFundraiserReportOrdersApprovedSiblingsFirstAndKeepsFormerContributions(t *testing.T) {
	ctx, db := t.Context(), dbtest.DB(t)
	treasurer := createUser(t, db, "Tomasz")
	parent := createUser(t, db, "Maria")
	other := createUser(t, db, "Ewa")
	pending := createUser(t, db, "Piotr")
	c := createClass(t, db, treasurer.ID)
	funds := fundsAt(db, september)
	f := createFund(t, funds, c.ID, "Trip", nil)
	reports := report.NewReportRepository(db)
	read := func(userID int64) *report.FundraiserReport {
		t.Helper()
		got, err := reports.Fundraiser(ctx, f.ID, userID, september)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if empty := read(treasurer.ID); len(empty.Children) != 0 || len(empty.Operations) != 0 || empty.AmountDue != 0 {
		t.Fatal(empty)
	}
	join(t, db, c, pending.ID, "Ada", false)
	left := join(t, db, c, parent.ID, "Adam", true)
	jan1 := join(t, db, c, parent.ID, "Jan", true)
	jan2 := join(t, db, c, parent.ID, "Jan", true)
	join(t, db, c, other.ID, "Ewa", true)
	deposit(t, db, parent)
	deposit(t, db, other)
	pay(t, funds, f.ID, left, parent.ID, 1000)
	pay(t, funds, f.ID, jan1, parent.ID, 2000)
	pay(t, funds, f.ID, jan1, other.ID, 1000)
	pay(t, funds, f.ID, jan2, other.ID, 10000)
	payout(t, funds, f.ID, treasurer.ID, 500)
	if err := class.NewClassRepository(db).RemoveChild(ctx, c.ID, left); err != nil {
		t.Fatal(err)
	}
	f.AmountPerChild = 8000
	if _, err := funds.Update(ctx, f.ID, *f); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []int64{pending.ID, createUser(t, db, "Outside").ID} {
		if _, err := reports.Fundraiser(ctx, f.ID, userID, september); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("user %d got %v", userID, err)
		}
	}
	a := report.FundraiserChild{Name: "Adam Nowak", HasLeft: true, Contribution: report.Contribution{PaidAmount: 1000}}
	e := report.FundraiserChild{Name: "Ewa Nowak", Contribution: report.Contribution{Payable: true, AmountDue: 8000}}
	j1 := report.FundraiserChild{Name: "Jan Nowak", Contribution: report.Contribution{Payable: true, PaidAmount: 3000, AmountDue: 5000}}
	j2 := report.FundraiserChild{Name: "Jan Nowak", Contribution: report.Contribution{Payable: true, PaidAmount: 10000}}
	check := func(userID int64, want ...report.FundraiserChild) {
		t.Helper()
		got := read(userID)
		if !reflect.DeepEqual(got.Children, want) || got.AmountDue != 13000 || got.TotalPayments != 14000 || got.Balance != 13500 || operationSum(got.Operations) != got.Balance {
			t.Fatalf("report for %d = %+v, want children %+v and 130 zł due", userID, got, want)
		}
	}
	check(treasurer.ID, a, e, j1, j2)
	check(parent.ID, j1, j2, a, e)
	if err := child.NewChildRepository(db).AddParent(ctx, jan2, treasurer.ID); err != nil {
		t.Fatal(err)
	}
	check(treasurer.ID, j2, a, e, j1)
}

func TestFundraiserReportReconcilesEveryLifetimeOperation(t *testing.T) {
	ctx, db := t.Context(), dbtest.DB(t)
	at := september.AddDate(-1, 0, 0)
	db = db.Session(&gorm.Session{NowFunc: func() time.Time { return at }})
	treasurer := createUser(t, db, "Anna")
	parent := createUser(t, db, "Marek")
	c := createClass(t, db, treasurer.ID)
	jan := join(t, db, c, parent.ID, "Jan", true)
	ola := join(t, db, c, treasurer.ID, "Ola", true)
	deposit(t, db, treasurer)
	deposit(t, db, parent)
	funds := fundraiser.NewFundraiserRepository(db)
	f := createFund(t, funds, c.ID, "Theatre", nil)
	pay(t, funds, f.ID, ola, treasurer.ID, 500)
	if _, err := funds.Withdraw(ctx, fundraiser.WithdrawParams{FundraiserID: f.ID, ChildID: ola, PaidByID: treasurer.ID}); err != nil {
		t.Fatal(err)
	}
	pay(t, funds, f.ID, ola, treasurer.ID, 500)
	if err := class.NewClassRepository(db).RemoveChild(ctx, c.ID, ola); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		pay(t, funds, f.ID, jan, parent.ID, 1000)
	}
	pay(t, funds, f.ID, jan, treasurer.ID, 4000)
	payout(t, funds, f.ID, treasurer.ID, 4000)
	if _, err := funds.CreateReturn(ctx, fundraiser.PayoutParams{FundraiserID: f.ID, TreasurerID: treasurer.ID, Amount: 1000, Title: "Discount"}); err != nil {
		t.Fatal(err)
	}
	if err := class.NewClassRepository(db).RemoveChild(ctx, c.ID, jan); err != nil {
		t.Fatal(err)
	}
	closeAt(t, db, f.ID, at)
	reports := report.NewReportRepository(db)
	if _, err := reports.Fundraiser(ctx, f.ID, parent.ID, september); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("former parent got %v", err)
	}
	got, err := reports.Fundraiser(ctx, f.ID, treasurer.ID, september)
	if err != nil {
		t.Fatal(err)
	}
	if got.ClosedAt == nil || !got.ClosedAt.Equal(at) || got.TotalPayments != 10000 || got.TotalPayouts != 3000 || got.ClosingRefunds != 7000 || got.Balance != 0 || operationSum(got.Operations) != 0 ||
		len(got.Children) != 1 || !got.Children[0].HasLeft || got.Children[0].PaidAmount != 10000 || got.Children[0].Payable || got.AmountDue != 0 {
		t.Fatalf("unexpected settlement: %+v", got)
	}
	ops := got.Operations
	if len(ops) != 15 || ops[0].Description != "Closing refund for Jan Nowak · Anna Nowak" || ops[0].Amount != -2800 ||
		ops[1].Description != "Closing refund for Jan Nowak · Marek Nowak" || ops[1].Amount != -4200 ||
		ops[2].Description != "Return: Discount" || ops[2].Amount != 1000 || ops[3].Description != "Payout: Tickets" || ops[3].Amount != -4000 ||
		ops[11].Description != "Refund for Ola Nowak · Anna Nowak" || ops[13].Description != "Withdrawal for Ola Nowak · Anna Nowak" {
		t.Fatalf("expected 15 separate operations newest first: %+v", ops)
	}
}
