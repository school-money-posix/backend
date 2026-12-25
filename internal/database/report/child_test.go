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
	"school-money-posix/backend/internal/database/report"

	"gorm.io/gorm"
)

func TestChildReportFollowsTheChildButLimitsEachTreasurerToTheirClass(t *testing.T) {
	ctx, db := t.Context(), dbtest.DB(t)
	before := time.Date(2026, 8, 31, 21, 59, 59, 0, time.UTC)
	db = db.Session(&gorm.Session{NowFunc: func() time.Time { return before }})
	treasurerA, treasurerB := createUser(t, db, "Anna"), createUser(t, db, "Bruno")
	piotr, maria := createUser(t, db, "Piotr"), createUser(t, db, "Maria")
	other := createUser(t, db, "Other")
	a, b := createClass(t, db, treasurerA.ID), createClass(t, db, treasurerB.ID)
	classes := class.NewClassRepository(db)
	children := child.NewChildRepository(db)
	id := join(t, db, a, piotr.ID, "Jan", true)
	if err := children.AddParent(ctx, id, maria.ID); err != nil {
		t.Fatal(err)
	}
	classmate := join(t, db, b, other.ID, "Ola", true)
	deposit(t, db, piotr)
	deposit(t, db, treasurerA)
	deposit(t, db, other)
	funds := fundsAt(db, before)
	ordinary := createFund(t, funds, a.ID, "Ordinary", nil)
	withdrawn := createFund(t, funds, a.ID, "Withdrawn", nil)
	full := createFund(t, funds, a.ID, "Old trip", nil)
	partial := createFund(t, funds, a.ID, "Old trip", nil)
	current := createFund(t, funds, b.ID, "New trip", nil)
	pay(t, funds, current.ID, classmate, other.ID, 1000)
	pay(t, funds, ordinary.ID, id, piotr.ID, 4000)
	pay(t, funds, withdrawn.ID, id, piotr.ID, 4000)
	if _, err := funds.Withdraw(ctx, fundraiser.WithdrawParams{FundraiserID: withdrawn.ID, ChildID: id, PaidByID: piotr.ID}); err != nil {
		t.Fatal(err)
	}
	pay(t, funds, full.ID, id, piotr.ID, 4000)
	payout(t, funds, full.ID, treasurerA.ID, 1000)
	pay(t, funds, partial.ID, id, treasurerA.ID, 2000)
	pay(t, funds, partial.ID, id, piotr.ID, 4000)
	payout(t, funds, partial.ID, treasurerA.ID, 3000)

	reports := report.NewReportRepository(db)
	read := func(userID int64) *report.ChildReport {
		t.Helper()
		got, err := reports.Child(ctx, id, userID, september)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "Jan Nowak" || operationSum(got.Operations) != got.TotalPayments-got.ClosingRefunds {
			t.Fatalf("unreconciled report: %+v", got)
		}
		return got
	}
	deny := func(users ...int64) {
		t.Helper()
		for _, u := range users {
			if _, err := reports.Child(ctx, id, u, september); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("user %d got %v, want not found", u, err)
			}
		}
	}

	deny(treasurerB.ID, other.ID)
	if got := read(treasurerA.ID); len(got.Fundraisers) != 4 || got.AmountDue != 26000 || !got.HasEarlierActivity {
		t.Fatalf("initial A: %+v", got)
	}

	if err := classes.RemoveChild(ctx, a.ID, id); err != nil {
		t.Fatal(err)
	}
	deny(treasurerA.ID, treasurerB.ID)
	former := read(piotr.ID)
	if former.Class != "" || former.Treasurer != "" || len(former.Fundraisers) != 2 || former.TotalPayments != 10000 || former.AmountDue != 0 || len(former.Operations) != 3 || former.Fundraisers[0].Payable {
		t.Fatalf("want two open former contributions with no obligation: %+v", former)
	}
	if _, err := classes.Join(ctx, id, piotr.ID, b.AccessCode); err != nil {
		t.Fatal(err)
	}
	deny(treasurerA.ID, treasurerB.ID, other.ID)
	if got := read(maria.ID); !reflect.DeepEqual(got, former) {
		t.Fatalf("pending B changed the second Parent's report: %+v", got)
	}

	// Return the entire payout after departure so closing gives back the full 40 zł.
	now := fundsAt(db, september)
	if _, err := now.CreateReturn(ctx, fundraiser.PayoutParams{FundraiserID: full.ID, TreasurerID: treasurerA.ID, Amount: 1000, Title: "Unused"}); err != nil {
		t.Fatal(err)
	}
	closeAt(t, db, full.ID, september)
	closeAt(t, db, partial.ID, september)
	got := read(piotr.ID)
	if len(got.Fundraisers) != 2 || got.Fundraisers[0].PaidAmount != 6000 || got.Fundraisers[1].PaidAmount != 4000 || !got.Fundraisers[1].Closed ||
		got.ClosingRefunds != 7000 || got.AmountDue != 0 || len(got.Operations) != 6 || got.Operations[0].Amount != -2000 || got.Operations[1].Amount != -1000 ||
		got.Operations[2].Amount != -4000 || got.Operations[2].Description != "Closing refund for Jan Nowak · Old trip · Piotr Nowak" {
		t.Fatalf("want separate partial and full refunds after departure: %+v", got)
	}

	if err := classes.ApproveJoinRequest(ctx, b.ID, id); err != nil {
		t.Fatal(err)
	}
	pay(t, now, current.ID, id, other.ID, 1200)
	deny(treasurerA.ID, other.ID)
	limited := read(treasurerB.ID)
	if limited.Treasurer != "Bruno Nowak" || len(limited.Fundraisers) != 1 || limited.Fundraisers[0].Goal != "New trip" || limited.TotalPayments != 1200 ||
		limited.AmountDue != 8800 || limited.ClosingRefunds != 0 || limited.HasEarlierActivity || len(limited.Operations) != 1 ||
		limited.Operations[0].Description != "Payment for Jan Nowak · New trip · Other Nowak" {
		t.Fatalf("B should see only Jan's current activity: %+v", limited)
	}
	parent := read(piotr.ID)
	if !reflect.DeepEqual(parent, read(maria.ID)) || len(parent.Fundraisers) != 3 || parent.TotalPayments != 11200 || parent.ClosingRefunds != 7000 ||
		parent.AmountDue != 8800 || !parent.HasEarlierActivity || len(parent.Operations) != 7 {
		t.Fatalf("both parents should see A and B: %+v", parent)
	}
	if err := children.AddParent(ctx, id, treasurerB.ID); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parent, read(treasurerB.ID)) {
		t.Fatal("linked Parent should take precedence over Treasurer")
	}

	if err := classes.RemoveChild(ctx, b.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, err := classes.Join(ctx, id, piotr.ID, a.AccessCode); err != nil {
		t.Fatal(err)
	}
	deny(treasurerA.ID)
	if err := classes.ApproveJoinRequest(ctx, a.ID, id); err != nil {
		t.Fatal(err)
	}
	pay(t, now, ordinary.ID, id, piotr.ID, 500)
	got = read(piotr.ID)
	if len(got.Fundraisers) != 4 || got.Fundraisers[3].PaidAmount != 500 || got.Fundraisers[3].AmountDue != 9500 || got.AmountDue != 19500 ||
		got.TotalPayments != 10500 || len(got.Operations) != 11 || !reflect.DeepEqual(got, read(treasurerA.ID)) {
		t.Fatalf("rejoining should restore A once: %+v", got)
	}
	var refunds int
	for _, op := range got.Operations {
		if op.Description == "Refund for Jan Nowak · Ordinary · Piotr Nowak" {
			refunds++
		}
	}
	if refunds != 1 {
		t.Fatalf("expected one earlier ordinary refund, got %d", refunds)
	}
}

func TestChildReportExcludesSiblingPaymentsAndEarlierActivity(t *testing.T) {
	ctx, db := t.Context(), dbtest.DB(t)
	treasurer, parent := createUser(t, db, "Anna"), createUser(t, db, "Piotr")
	c := createClass(t, db, treasurer.ID)
	jan := join(t, db, c, parent.ID, "Jan", true)
	ola := join(t, db, c, parent.ID, "Ola", true)
	deposit(t, db, parent)
	august := fundsAt(db, september.AddDate(0, -1, 0))
	trip := createFund(t, august, c.ID, "Trip", nil)
	pay(t, august, trip.ID, ola, parent.ID, 7500)
	pay(t, fundsAt(db, september), trip.ID, jan, parent.ID, 1000)

	got, err := report.NewReportRepository(db).Child(ctx, jan, parent.ID, september)
	if err != nil {
		t.Fatal(err)
	}
	if got.HasEarlierActivity || got.TotalPayments != 1000 || got.AmountDue != 9000 ||
		len(got.Fundraisers) != 1 || got.Fundraisers[0].PaidAmount != 1000 || len(got.Operations) != 1 ||
		got.Operations[0].Description != "Payment for Jan Nowak · Trip · Piotr Nowak" || got.Operations[0].Amount != 1000 {
		t.Fatalf("expected only Jan's September payment: %+v", got)
	}
}

func TestChildReportWarsawCutoffAndZeroPaidRows(t *testing.T) {
	ctx, db := t.Context(), dbtest.DB(t)
	treasurer, parent := createUser(t, db, "Anna"), createUser(t, db, "Piotr")
	c := createClass(t, db, treasurer.ID)
	id := join(t, db, c, parent.ID, "Jan", false)
	cutoff := time.Date(2026, 8, 31, 22, 0, 0, 0, time.UTC)
	before := cutoff.Add(-time.Second)
	funds := fundsAt(db, before)
	createFund(t, funds, c.ID, "Excluded", &before)
	createFund(t, funds, c.ID, "At midnight", &cutoff)
	over := createFund(t, funds, c.ID, "Reduced price", nil)
	createFund(t, funds, c.ID, "New", nil)
	reports := report.NewReportRepository(db)
	got, err := reports.Child(ctx, id, parent.ID, cutoff)
	if err != nil || got.Class != "" || len(got.Fundraisers) != 0 || got.AmountDue != 0 {
		t.Fatalf("pending: %+v %v", got, err)
	}
	if err := class.NewClassRepository(db).ApproveJoinRequest(ctx, c.ID, id); err != nil {
		t.Fatal(err)
	}
	deposit(t, db, parent)
	pay(t, funds, over.ID, id, parent.ID, 10000)
	over.AmountPerChild = 8000
	if _, err := funds.Update(ctx, over.ID, *over); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{treasurer.ID, parent.ID} {
		got, err := reports.Child(ctx, id, u, cutoff)
		if err != nil {
			t.Fatal(err)
		}
		if !got.PeriodStart.Equal(cutoff) || !got.HasEarlierActivity || len(got.Fundraisers) != 3 || got.Fundraisers[2].Goal != "At midnight" ||
			got.Fundraisers[2].Payable || got.Fundraisers[1].AmountDue != 0 || got.TotalPayments != 10000 || got.AmountDue != 10000 {
			t.Fatalf("wrong boundary or price reduction: %+v", got)
		}
	}
}
