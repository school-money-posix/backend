package database_test

import (
	"cmp"
	"errors"
	"testing"

	"school-money-posix/backend/internal/database"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/util"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestAccountConstraints(t *testing.T) {
	tests := []struct {
		name     string
		accounts []model.Account
		wantErr  error
	}{
		{
			name:     "account cannot go negative",
			accounts: []model.Account{{Balance: -1}},
			wantErr:  gorm.ErrCheckConstraintViolated,
		},
		{
			name:     "iban is unique",
			accounts: []model.Account{{IBAN: "PL61109010140000071219812874"}, {IBAN: "PL61109010140000071219812874"}},
			wantErr:  gorm.ErrDuplicatedKey,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := dbtest.DB(t)
			var err error
			for _, a := range tt.accounts {
				if _, err = createAccount(t, db, a); err != nil {
					break
				}
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("create accounts: got error %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestTransferConstraints(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		to      string
		amount  int64
		kind    model.TransferKind
		wantErr error
	}{
		{name: "valid", from: "a", to: "b", amount: 1},
		{name: "amount must be positive", from: "a", to: "b", amount: 0, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "accounts must differ", from: "a", to: "a", amount: 1, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "account must exist", from: "a", to: "missing", amount: 1, wantErr: gorm.ErrForeignKeyViolated},
		{name: "deposit has no source", to: "a", amount: 1, kind: model.TransferKindDeposit},
		{name: "withdrawal has no destination", from: "a", amount: 1, kind: model.TransferKindWithdrawal},
		{name: "deposit cannot have a source", from: "a", to: "b", amount: 1, kind: model.TransferKindDeposit, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "withdrawal cannot have a destination", from: "a", to: "b", amount: 1, kind: model.TransferKindWithdrawal, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "transfer needs a source", to: "b", amount: 1, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "transfer needs a destination", from: "a", amount: 1, wantErr: gorm.ErrCheckConstraintViolated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := dbtest.DB(t)
			ids := map[string]int64{"missing": -1}
			for _, name := range []string{"a", "b"} {
				id, err := createAccount(t, db, model.Account{})
				if err != nil {
					t.Fatalf("create account: %v", err)
				}
				ids[name] = id
			}
			account := func(name string) *int64 {
				if name == "" {
					return nil
				}
				id := ids[name]
				return &id
			}

			err := gorm.G[model.Transfer](db).Create(t.Context(), &model.Transfer{
				FromAccountID: account(tt.from),
				ToAccountID:   account(tt.to),
				Amount:        tt.amount,
				Kind:          cmp.Or(tt.kind, model.TransferKindTransfer),
				Title:         "test",
			})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("create transfer: got error %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestMigrateKeepsSavedExternalAccounts(t *testing.T) {
	db := dbtest.DB(t)
	iban := "PL61109010140000071219812874"
	saved := model.User{Email: "ann@example.com", ExternalIBAN: &iban}
	if err := gorm.G[model.User](db).Create(t.Context(), &saved); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := db.Migrator().RenameColumn(&model.User{}, "external_iban", "payout_iban"); err != nil {
		t.Fatalf("restore the old column: %v", err)
	}

	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	migrated, err := gorm.G[model.User](db).
		Where("id = ?", saved.ID).
		First(t.Context())
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if migrated.ExternalIBAN == nil || *migrated.ExternalIBAN != iban {
		t.Fatalf("external IBAN = %v, want %q", migrated.ExternalIBAN, iban)
	}
}

func TestMigrateWithBothExternalAccountColumns(t *testing.T) {
	db := dbtest.DB(t)
	if err := db.Exec("ALTER TABLE users ADD COLUMN payout_iban varchar(28)").Error; err != nil {
		t.Fatalf("add the old column: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Migrator().DropColumn(&model.User{}, "payout_iban"); err != nil {
			t.Errorf("drop the old column: %v", err)
		}
	})

	if err := database.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
}

func createAccount(t *testing.T, db *gorm.DB, a model.Account) (int64, error) {
	t.Helper()
	if a.IBAN == "" {
		a.IBAN = util.NewIBAN()
	}
	err := gorm.G[model.Account](db).Create(t.Context(), &a)
	return a.ID, err
}
