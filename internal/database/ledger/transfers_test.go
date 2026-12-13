package ledger_test

import (
	"cmp"
	"errors"
	"strings"
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestTransfer(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)
	from := fundedAccount(t, db, 100)
	to := fundedAccount(t, db, 0)

	transfer, err := l.Transfer(t.Context(), ledger.TransferParams{
		FromAccountID: from,
		ToAccountID:   to,
		Amount:        100,
		Kind:          model.TransferKindTransfer,
		Title:         "lunch money",
	})
	if err != nil {
		t.Fatalf("Transfer: %v", err)
	}
	if transfer.ID == 0 || transfer.FromAccountID == nil || *transfer.FromAccountID != from ||
		transfer.ToAccountID == nil || *transfer.ToAccountID != to || transfer.Amount != 100 ||
		transfer.Kind != model.TransferKindTransfer || transfer.Title != "lunch money" || transfer.CreatedAt.IsZero() {
		t.Fatalf("Transfer = %+v, want the stored transfer", transfer)
	}

	assertBalance(t, db, from, 0)
	assertBalance(t, db, to, 100)
	assertTransferCount(t, db, 1)
}

func TestTransferRejected(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		to      string
		amount  int64
		kind    model.TransferKind
		wantErr error
	}{
		{name: "zero amount", from: "a", to: "b", amount: 0, wantErr: ledger.ErrInvalidAmount},
		{name: "deposit kind", from: "a", to: "b", amount: 5, kind: model.TransferKindDeposit, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "withdrawal kind", from: "a", to: "b", amount: 5, kind: model.TransferKindWithdrawal, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "negative amount", from: "a", to: "b", amount: -5, wantErr: ledger.ErrInvalidAmount},
		{name: "same account", from: "a", to: "a", amount: 5, wantErr: ledger.ErrSameAccount},
		{name: "insufficient funds", from: "a", to: "b", amount: 101, wantErr: ledger.ErrInsufficientFunds},
		{name: "from external account", from: "external", to: "b", amount: 5, wantErr: ledger.ErrExternalAccount},
		{name: "to external account", from: "a", to: "external", amount: 5, wantErr: ledger.ErrExternalAccount},
		{name: "missing from account", from: "missing", to: "b", amount: 5, wantErr: gorm.ErrRecordNotFound},
		{name: "missing to account", from: "a", to: "missing", amount: 5, wantErr: gorm.ErrRecordNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := dbtest.DB(t)
			ids := map[string]int64{
				"a":        fundedAccount(t, db, 100),
				"b":        fundedAccount(t, db, 0),
				"external": externalAccount(t, db),
				"missing":  999,
			}

			_, err := ledger.New(db).Transfer(t.Context(), ledger.TransferParams{
				FromAccountID: ids[tt.from],
				ToAccountID:   ids[tt.to],
				Amount:        tt.amount,
				Kind:          cmp.Or(tt.kind, model.TransferKindTransfer),
				Title:         "test",
			})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Transfer error = %v, want %v", err, tt.wantErr)
			}

			assertBalance(t, db, ids["a"], 100)
			assertBalance(t, db, ids["b"], 0)
			assertBalance(t, db, ids["external"], 0)
			assertTransferCount(t, db, 0)
		})
	}
}

func TestTransferRolledBackWithCallerTransaction(t *testing.T) {
	db := dbtest.DB(t)
	from := fundedAccount(t, db, 100)
	to := fundedAccount(t, db, 0)
	errCaller := errors.New("caller failed")

	err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := ledger.New(tx).Transfer(t.Context(), transferParams(from, to, 40)); err != nil {
			return err
		}
		return errCaller
	})
	if !errors.Is(err, errCaller) {
		t.Fatalf("transaction error = %v, want %v", err, errCaller)
	}

	assertBalance(t, db, from, 100)
	assertBalance(t, db, to, 0)
	assertTransferCount(t, db, 0)
}

func TestFailedTransferKeepsCallerTransactionUsable(t *testing.T) {
	db := dbtest.DB(t)
	from := fundedAccount(t, db, 100)
	to := fundedAccount(t, db, 0)

	err := db.Transaction(func(tx *gorm.DB) error {
		l := ledger.New(tx)
		if _, err := l.Transfer(t.Context(), transferParams(from, to, 101)); !errors.Is(err, ledger.ErrInsufficientFunds) {
			t.Errorf("Transfer over balance error = %v, want %v", err, ledger.ErrInsufficientFunds)
		}

		tooLongKind := transferParams(from, to, 10)
		tooLongKind.Kind = model.TransferKind(strings.Repeat("x", 33))
		if _, err := l.Transfer(t.Context(), tooLongKind); err == nil {
			t.Error("Transfer with a kind longer than the column succeeded")
		}

		_, err := l.Transfer(t.Context(), transferParams(from, to, 40))
		return err
	})
	if err != nil {
		t.Fatalf("transaction: %v", err)
	}

	assertBalance(t, db, from, 60)
	assertBalance(t, db, to, 40)
	assertTransferCount(t, db, 1)
}

func transferParams(from, to, amount int64) ledger.TransferParams {
	return ledger.TransferParams{
		FromAccountID: from,
		ToAccountID:   to,
		Amount:        amount,
		Kind:          model.TransferKindTransfer,
		Title:         "test",
	}
}

func fundedAccount(t *testing.T, db *gorm.DB, balance int64) int64 {
	t.Helper()
	account, err := ledger.New(db).CreateAccount(t.Context())
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := gorm.G[model.Account](db).Where("id = ?", account.ID).Update(t.Context(), "balance", balance); err != nil {
		t.Fatalf("fund account: %v", err)
	}
	return account.ID
}

func externalAccount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	external, err := ledger.New(db).EnsureExternalAccount(t.Context())
	if err != nil {
		t.Fatalf("EnsureExternalAccount: %v", err)
	}
	return external.ID
}

func assertBalance(t *testing.T, db *gorm.DB, accountID, want int64) {
	t.Helper()
	account, err := ledger.New(db).GetAccount(t.Context(), accountID)
	if err != nil {
		t.Fatalf("GetAccount(%d): %v", accountID, err)
	}
	if account.Balance != want {
		t.Errorf("account %d balance = %d, want %d", accountID, account.Balance, want)
	}
}

func assertTransferCount(t *testing.T, db *gorm.DB, want int) {
	t.Helper()
	transfers, err := gorm.G[model.Transfer](db).Find(t.Context())
	if err != nil {
		t.Fatalf("find transfers: %v", err)
	}
	if len(transfers) != want {
		t.Errorf("%d transfers, want %d", len(transfers), want)
	}
}
