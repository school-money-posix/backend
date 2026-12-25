package report_test

import (
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/report"
)

func TestReportsKeepHistoryBeyondPostgresParameterLimit(t *testing.T) {
	ctx, db := t.Context(), dbtest.DB(t)
	parent := createUser(t, db, "Anna")
	c := createClass(t, db, parent.ID)
	jan := join(t, db, c, parent.ID, "Jan", true)
	deposit(t, db, parent)
	funds := fundsAt(db, september)
	trip := createFund(t, funds, c.ID, "Trip", nil)
	pay(t, funds, trip.ID, jan, parent.ID, 1)
	if _, err := funds.Withdraw(ctx, fundraiser.WithdrawParams{FundraiserID: trip.ID, ChildID: jan, PaidByID: parent.ID}); err != nil {
		t.Fatal(err)
	}

	// Copy a payment and its withdrawal together so the ledger stays balanced.
	// A single IN query for all transfer IDs would exceed PostgreSQL's 65,535 parameters.
	const pairs = 32768
	err := db.Exec(`WITH copies AS (
		INSERT INTO transfers (from_account_id, to_account_id, amount, kind, title, details, created_at)
		SELECT from_account_id, to_account_id, amount, kind, title, details, created_at
		FROM transfers CROSS JOIN generate_series(1, ?)
		WHERE from_account_id = ? OR to_account_id = ?
		RETURNING id, from_account_id, amount, created_at
	)
	INSERT INTO fundraiser_payments (fundraiser_id, child_id, transfer_id, amount, created_at)
	SELECT ?, ?, id, CASE WHEN from_account_id = ? THEN amount ELSE -amount END, created_at
	FROM copies`, pairs-1, trip.AccountID, trip.AccountID, trip.ID, jan, *parent.WalletAccountID).Error
	if err != nil {
		t.Fatal(err)
	}
	pay(t, funds, trip.ID, jan, parent.ID, 500)

	reports := report.NewReportRepository(db)
	checkHistory := func(t *testing.T, ops []report.Operation) {
		t.Helper()
		if len(ops) != 2*pairs+1 || operationSum(ops) != 500 || ops[0].Amount != 500 {
			t.Fatalf("got %d operations, sum %d, want all payments and withdrawals newest first", len(ops), operationSum(ops))
		}
	}
	t.Run("child", func(t *testing.T) {
		got, err := reports.Child(ctx, jan, parent.ID, september)
		if err != nil {
			t.Fatal(err)
		}
		checkHistory(t, got.Operations)
		if got.Operations[0].Description != "Payment for Jan Nowak · Trip · Anna Nowak" {
			t.Fatal(got.Operations[0])
		}
	})
	t.Run("fundraiser", func(t *testing.T) {
		got, err := reports.Fundraiser(ctx, trip.ID, parent.ID, september)
		if err != nil {
			t.Fatal(err)
		}
		checkHistory(t, got.Operations)
		if got.Balance != 500 {
			t.Fatalf("balance = %d, want 500", got.Balance)
		}
	})
	t.Run("class", func(t *testing.T) {
		got, err := reports.Class(ctx, c.ID, parent.ID, september)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Operations) != 10 || got.Operations[0].Amount != 500 || got.TotalPayments != 500 {
			t.Fatalf("got %d recent operations, total payments %d", len(got.Operations), got.TotalPayments)
		}
	})
}
