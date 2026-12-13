package ledger_test

import (
	"errors"
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestDeposit(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)
	account := newAccount(t, db)

	transfer, err := l.Deposit(t.Context(), account, 250, "top-up")
	if err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	if transfer.FromAccountID != nil || transfer.ToAccountID == nil || *transfer.ToAccountID != account ||
		transfer.Amount != 250 || transfer.Kind != model.TransferKindDeposit || transfer.Title != "top-up" {
		t.Fatalf("Deposit = %+v, want a deposit of 250 into account %d with no source", transfer, account)
	}

	assertBalance(t, db, account, 250)
	assertLedgerConsistent(t, db)
}

func TestWithdraw(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)
	account := newAccount(t, db)
	if _, err := l.Deposit(t.Context(), account, 250, "top-up"); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	transfer, err := l.Withdraw(t.Context(), account, 100, "PL61109010140000071219812874")
	if err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	if transfer.FromAccountID == nil || *transfer.FromAccountID != account || transfer.ToAccountID != nil ||
		transfer.Amount != 100 || transfer.Kind != model.TransferKindWithdrawal || transfer.Title != "PL61109010140000071219812874" {
		t.Fatalf("Withdraw = %+v, want a withdrawal of 100 from account %d with no destination", transfer, account)
	}

	assertBalance(t, db, account, 150)
	assertLedgerConsistent(t, db)
}

func TestDepositAndWithdrawRejected(t *testing.T) {
	tests := []struct {
		name     string
		withdraw bool
		account  string
		amount   int64
		wantErr  error
	}{
		{name: "deposit zero", account: "a", amount: 0, wantErr: ledger.ErrInvalidAmount},
		{name: "withdraw negative", withdraw: true, account: "a", amount: -1, wantErr: ledger.ErrInvalidAmount},
		{name: "withdraw over balance", withdraw: true, account: "a", amount: 101, wantErr: ledger.ErrInsufficientFunds},
		{name: "deposit to external account", account: "external", amount: 10, wantErr: ledger.ErrExternalAccount},
		{name: "withdraw from external account", withdraw: true, account: "external", amount: 10, wantErr: ledger.ErrExternalAccount},
		{name: "deposit to missing account", account: "missing", amount: 10, wantErr: gorm.ErrRecordNotFound},
		{name: "withdraw from missing account", withdraw: true, account: "missing", amount: 10, wantErr: gorm.ErrRecordNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := dbtest.DB(t)
			l := ledger.New(db)
			ids := map[string]int64{
				"a":        newAccount(t, db),
				"external": externalAccount(t, db),
				"missing":  999,
			}
			if _, err := l.Deposit(t.Context(), ids["a"], 100, "top-up"); err != nil {
				t.Fatalf("Deposit: %v", err)
			}

			var err error
			if tt.withdraw {
				_, err = l.Withdraw(t.Context(), ids[tt.account], tt.amount, "test")
			} else {
				_, err = l.Deposit(t.Context(), ids[tt.account], tt.amount, "test")
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			assertBalance(t, db, ids["a"], 100)
			assertBalance(t, db, ids["external"], 0)
			assertTransferCount(t, db, 1)
			assertLedgerConsistent(t, db)
		})
	}
}

func TestMoneyIsConserved(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)
	alice, bob, fund := newAccount(t, db), newAccount(t, db), newAccount(t, db)
	ctx := t.Context()

	steps := []struct {
		name    string
		run     func() error
		wantErr error
	}{
		{"alice tops up 500", func() error { _, err := l.Deposit(ctx, alice, 500, "top-up"); return err }, nil},
		{"bob tops up 200", func() error { _, err := l.Deposit(ctx, bob, 200, "top-up"); return err }, nil},
		{"alice pays 300", func() error { _, err := l.Transfer(ctx, transferParams(alice, fund, 300)); return err }, nil},
		{"bob pays 200", func() error { _, err := l.Transfer(ctx, transferParams(bob, fund, 200)); return err }, nil},
		{"fund returns 100 to alice", func() error { _, err := l.Transfer(ctx, transferParams(fund, alice, 100)); return err }, nil},
		{"alice withdraws 250", func() error { _, err := l.Withdraw(ctx, alice, 250, "out"); return err }, nil},
		{"bob withdraws from empty wallet", func() error { _, err := l.Withdraw(ctx, bob, 1, "out"); return err }, ledger.ErrInsufficientFunds},
		{"fund pays out more than it has", func() error { _, err := l.Transfer(ctx, transferParams(fund, bob, 401)); return err }, ledger.ErrInsufficientFunds},
		{"fund pays out everything", func() error { _, err := l.Transfer(ctx, transferParams(fund, bob, 400)); return err }, nil},
	}
	for _, step := range steps {
		if err := step.run(); !errors.Is(err, step.wantErr) {
			t.Fatalf("%s: error = %v, want %v", step.name, err, step.wantErr)
		}
		assertLedgerConsistent(t, db)
	}

	assertBalance(t, db, alice, 50)
	assertBalance(t, db, bob, 400)
	assertBalance(t, db, fund, 0)
}

func newAccount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	account, err := ledger.New(db).CreateAccount(t.Context())
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	return account.ID
}

func assertLedgerConsistent(t *testing.T, db *gorm.DB) {
	t.Helper()
	var total, net int64
	if err := db.WithContext(t.Context()).Raw("SELECT COALESCE(SUM(balance), 0) FROM accounts").Scan(&total).Error; err != nil {
		t.Fatalf("sum balances: %v", err)
	}
	err := db.WithContext(t.Context()).Raw(
		"SELECT COALESCE(SUM(CASE kind WHEN ? THEN amount WHEN ? THEN -amount ELSE 0 END), 0) FROM transfers",
		model.TransferKindDeposit, model.TransferKindWithdrawal,
	).Scan(&net).Error
	if err != nil {
		t.Fatalf("sum deposits and withdrawals: %v", err)
	}
	if total != net {
		t.Errorf("sum of all balances = %d, want %d (deposits minus withdrawals)", total, net)
	}

	var mismatched []int64
	err = db.WithContext(t.Context()).Raw(`
		SELECT a.id FROM accounts a
		WHERE a.balance <> COALESCE((SELECT SUM(amount) FROM transfers WHERE to_account_id = a.id), 0)
		                 - COALESCE((SELECT SUM(amount) FROM transfers WHERE from_account_id = a.id), 0)`,
	).Scan(&mismatched).Error
	if err != nil {
		t.Fatalf("compare balances with transfers: %v", err)
	}
	if len(mismatched) > 0 {
		t.Errorf("accounts %v: balance does not match transfer history", mismatched)
	}
}
