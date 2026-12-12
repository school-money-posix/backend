package ledger_test

import (
	"errors"
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestCreateAccount(t *testing.T) {
	l := ledger.New(dbtest.DB(t))

	created, err := l.CreateAccount(t.Context())
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if created.ID == 0 || !util.ValidIBAN(created.IBAN) || created.Balance != 0 ||
		created.Kind != model.AccountKindStandard || created.CreatedAt.IsZero() {
		t.Fatalf("CreateAccount = %+v, want a new empty standard account with a valid IBAN", created)
	}

	got, err := l.GetAccount(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if got.IBAN != created.IBAN || got.Balance != 0 || got.Kind != model.AccountKindStandard {
		t.Fatalf("GetAccount = %+v, want %+v", got, created)
	}
}

func TestCreateAccountRetriesTakenIBANInsideTransaction(t *testing.T) {
	db := dbtest.DB(t)
	taken, free := util.NewIBAN(), util.NewIBAN()
	if _, err := ledger.NewWithIBANs(db, taken).CreateAccount(t.Context()); err != nil {
		t.Fatalf("create account with taken IBAN: %v", err)
	}

	var created *model.Account
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		if created, err = ledger.NewWithIBANs(tx, taken, free).CreateAccount(t.Context()); err != nil {
			return err
		}
		_, err = ledger.New(tx).CreateAccount(t.Context())
		return err
	})
	if err != nil {
		t.Fatalf("transaction: %v", err)
	}
	if created.IBAN != free {
		t.Fatalf("CreateAccount IBAN = %s, want %s", created.IBAN, free)
	}
}

func TestCreateAccountGivesUpAfterRepeatedCollisions(t *testing.T) {
	db := dbtest.DB(t)
	taken := util.NewIBAN()
	if _, err := ledger.NewWithIBANs(db, taken).CreateAccount(t.Context()); err != nil {
		t.Fatalf("create account with taken IBAN: %v", err)
	}

	if _, err := ledger.NewWithIBANs(db, taken).CreateAccount(t.Context()); err == nil {
		t.Fatal("CreateAccount succeeded with only taken IBANs available")
	}
}

func TestGetAccountNotFound(t *testing.T) {
	_, err := ledger.New(dbtest.DB(t)).GetAccount(t.Context(), 999)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("GetAccount error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestEnsureExternalAccountReturnsExisting(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)

	first, err := l.EnsureExternalAccount(t.Context())
	if err != nil {
		t.Fatalf("EnsureExternalAccount: %v", err)
	}
	second, err := l.EnsureExternalAccount(t.Context())
	if err != nil {
		t.Fatalf("EnsureExternalAccount again: %v", err)
	}
	if first.ID != second.ID || first.Kind != model.AccountKindExternal || !util.ValidIBAN(first.IBAN) {
		t.Fatalf("EnsureExternalAccount = %+v then %+v, want the same external account", first, second)
	}

	externals, err := gorm.G[model.Account](db).Where("kind = ?", model.AccountKindExternal).Find(t.Context())
	if err != nil {
		t.Fatalf("find external accounts: %v", err)
	}
	if len(externals) != 1 {
		t.Fatalf("%d external accounts, want 1", len(externals))
	}
}

func TestEnsureExternalAccountCreatesMissing(t *testing.T) {
	db := dbtest.DB(t)
	if _, err := gorm.G[model.Account](db).Where("kind = ?", model.AccountKindExternal).Delete(t.Context()); err != nil {
		t.Fatalf("delete external account: %v", err)
	}
	taken, free := util.NewIBAN(), util.NewIBAN()
	if _, err := ledger.NewWithIBANs(db, taken).CreateAccount(t.Context()); err != nil {
		t.Fatalf("create account with taken IBAN: %v", err)
	}

	external, err := ledger.NewWithIBANs(db, taken, free).EnsureExternalAccount(t.Context())
	if err != nil {
		t.Fatalf("EnsureExternalAccount: %v", err)
	}
	if external.Kind != model.AccountKindExternal || external.IBAN != free {
		t.Fatalf("EnsureExternalAccount = %+v, want a new external account with IBAN %s", external, free)
	}
}
