package wallet_test

import (
	"errors"
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestGetOpensWalletOfUserCreatedBeforeWallets(t *testing.T) {
	db := dbtest.DB(t)
	w := wallet.NewWalletRepository(db)
	legacy := model.User{FirstName: "Old", LastName: "User", Email: "old@example.com", PasswordHash: "hash"}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatalf("create user without a wallet: %v", err)
	}
	anna := legacy.ID

	first, err := w.Get(t.Context(), anna)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !util.ValidIBAN(first.IBAN) || first.Balance != 0 {
		t.Fatalf("Get = %+v, want an empty account with a valid IBAN", first)
	}

	second, err := w.Get(t.Context(), anna)
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("second Get opened account %d, want %d", second.ID, first.ID)
	}

	piotr, err := w.Get(t.Context(), newUser(t, db, "piotr@example.com"))
	if err != nil {
		t.Fatalf("Get for another user: %v", err)
	}
	if piotr.ID == first.ID {
		t.Fatal("two users share one account")
	}
}

func TestNewUserAlreadyHasWallet(t *testing.T) {
	db := dbtest.DB(t)
	id := newUser(t, db, "anna@example.com")

	u, err := user.NewUserRepository(db).GetByID(t.Context(), id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if u.WalletAccountID == nil {
		t.Fatal("a new user has no wallet account")
	}
	account, err := wallet.NewWalletRepository(db).Get(t.Context(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if account.ID != *u.WalletAccountID {
		t.Fatalf("wallet account = %d, want %d", account.ID, *u.WalletAccountID)
	}
}

func TestRejectedSignupLeavesNoAccountBehind(t *testing.T) {
	db := dbtest.DB(t)
	repo := user.NewUserRepository(db)
	newUser(t, db, "anna@example.com")
	var before int64
	db.Model(&model.Account{}).Count(&before)

	_, err := repo.Create(t.Context(), user.CreateUserParams{FirstName: "A", LastName: "B", Email: "ANNA@example.com", PasswordHash: "hash"})
	if !errors.Is(err, gorm.ErrDuplicatedKey) {
		t.Fatalf("Create with a taken e-mail error = %v, want %v", err, gorm.ErrDuplicatedKey)
	}
	var after int64
	db.Model(&model.Account{}).Count(&after)
	if after != before {
		t.Fatalf("accounts = %d, want %d: the failed signup left one behind", after, before)
	}
}

func TestGetUnknownUser(t *testing.T) {
	_, err := wallet.NewWalletRepository(dbtest.DB(t)).Get(t.Context(), 999)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("Get error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestDepositAndTransferToExternalAccount(t *testing.T) {
	db := dbtest.DB(t)
	w := wallet.NewWalletRepository(db)
	anna := newUser(t, db, "anna@example.com")
	setExternalIBAN(t, db, anna)

	if _, err := w.Deposit(t.Context(), anna, 10000, "Top-up with BLIK", ""); err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	transfer, err := w.TransferToExternalAccount(t.Context(), anna, 2500, "Wypłata")
	if err != nil {
		t.Fatalf("TransferToExternalAccount: %v", err)
	}
	if transfer.Details != "PL61 … 2874" {
		t.Fatalf("withdrawal details = %q, want the masked external IBAN", transfer.Details)
	}
	if transfer.Kind != model.TransferKindWithdrawal || transfer.Amount != 2500 {
		t.Fatalf("TransferToExternalAccount = %+v, want a withdrawal of 2500", transfer)
	}

	account, err := w.Get(t.Context(), anna)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if account.Balance != 7500 {
		t.Fatalf("balance = %d, want 7500", account.Balance)
	}
}

func TestTransferToExternalAccountRejected(t *testing.T) {
	db := dbtest.DB(t)
	w := wallet.NewWalletRepository(db)
	anna := newUser(t, db, "anna@example.com")
	if _, err := w.Deposit(t.Context(), anna, 1000, "Top-up", ""); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	if _, err := w.TransferToExternalAccount(t.Context(), anna, 500, "x"); !errors.Is(err, wallet.ErrNoExternalAccount) {
		t.Fatalf("without an external account error = %v, want %v", err, wallet.ErrNoExternalAccount)
	}

	setExternalIBAN(t, db, anna)
	if _, err := w.TransferToExternalAccount(t.Context(), anna, 1001, "x"); !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("overdraw error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}

	account, err := w.Get(t.Context(), anna)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if account.Balance != 1000 {
		t.Fatalf("balance = %d, want 1000 after the rejected withdrawals", account.Balance)
	}
}

func TestListTransactions(t *testing.T) {
	db := dbtest.DB(t)
	w := wallet.NewWalletRepository(db)
	anna := newUser(t, db, "anna@example.com")
	piotr := newUser(t, db, "piotr@example.com")
	setExternalIBAN(t, db, anna)

	for _, title := range []string{"one", "two", "three"} {
		if _, err := w.Deposit(t.Context(), anna, 1000, title, ""); err != nil {
			t.Fatalf("Deposit: %v", err)
		}
	}
	if _, err := w.TransferToExternalAccount(t.Context(), anna, 100, "four"); err != nil {
		t.Fatalf("TransferToExternalAccount: %v", err)
	}
	if _, err := w.Deposit(t.Context(), piotr, 5000, "other wallet", ""); err != nil {
		t.Fatalf("Deposit for another user: %v", err)
	}

	page, err := w.ListTransactions(t.Context(), anna, ledger.DirectionAny, 2, 0)
	if err != nil {
		t.Fatalf("ListTransactions: %v", err)
	}
	if page.Total != 4 || len(page.Items) != 2 || page.Items[0].Title != "four" || page.Items[1].Title != "three" {
		t.Fatalf("first page = %d total, %+v, want the 2 newest of 4", page.Total, page.Items)
	}

	outgoing, err := w.ListTransactions(t.Context(), anna, ledger.DirectionOut, 10, 0)
	if err != nil {
		t.Fatalf("ListTransactions outgoing: %v", err)
	}
	if outgoing.Total != 1 || len(outgoing.Items) != 1 || outgoing.Items[0].Title != "four" {
		t.Fatalf("outgoing = %d total, %+v, want only four", outgoing.Total, outgoing.Items)
	}

	page, err = w.ListTransactions(t.Context(), anna, ledger.DirectionAny, 2, 2)
	if err != nil {
		t.Fatalf("ListTransactions page 2: %v", err)
	}
	if len(page.Items) != 2 || page.Items[0].Title != "two" || page.Items[1].Title != "one" {
		t.Fatalf("second page = %+v, want two and one", page.Items)
	}
}

func TestListTransactionsEmpty(t *testing.T) {
	db := dbtest.DB(t)
	page, err := wallet.NewWalletRepository(db).ListTransactions(t.Context(), newUser(t, db, "anna@example.com"), ledger.DirectionAny, 20, 0)
	if err != nil {
		t.Fatalf("ListTransactions: %v", err)
	}
	if page.Total != 0 || len(page.Items) != 0 || page.AccountID == 0 {
		t.Fatalf("ListTransactions = %+v, want an empty page for an opened account", page)
	}
}

func newUser(t *testing.T, db *gorm.DB, email string) int64 {
	t.Helper()
	u, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{FirstName: "Test", LastName: "User", Email: email, PasswordHash: "hash"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u.ID
}

func setExternalIBAN(t *testing.T, db *gorm.DB, userID int64) {
	t.Helper()
	if _, err := user.NewUserRepository(db).SetExternalIBAN(t.Context(), userID, "PL61109010140000071219812874"); err != nil {
		t.Fatalf("set external iban: %v", err)
	}
}
