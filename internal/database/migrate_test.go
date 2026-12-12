package database_test

import (
	"errors"
	"testing"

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
			name:     "standard account cannot go negative",
			accounts: []model.Account{{Kind: model.AccountKindStandard, Balance: -1}},
			wantErr:  gorm.ErrCheckConstraintViolated,
		},
		{
			name:     "only one external account",
			accounts: []model.Account{{Kind: model.AccountKindExternal}},
			wantErr:  gorm.ErrDuplicatedKey,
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

func TestExternalAccountCanGoNegative(t *testing.T) {
	db := dbtest.DB(t)
	n, err := gorm.G[model.Account](db).Where("kind = ?", model.AccountKindExternal).Update(t.Context(), "balance", -1)
	if err != nil {
		t.Fatalf("update external balance: %v", err)
	}
	if n != 1 {
		t.Fatalf("updated %d external accounts, want 1", n)
	}
}

func TestTransferConstraints(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		to      string
		amount  int64
		wantErr error
	}{
		{name: "valid", from: "a", to: "b", amount: 1},
		{name: "amount must be positive", from: "a", to: "b", amount: 0, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "accounts must differ", from: "a", to: "a", amount: 1, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "account must exist", from: "a", to: "missing", amount: 1, wantErr: gorm.ErrForeignKeyViolated},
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

			err := gorm.G[model.Transfer](db).Create(t.Context(), &model.Transfer{
				FromAccountID: ids[tt.from],
				ToAccountID:   ids[tt.to],
				Amount:        tt.amount,
				Kind:          model.TransferKindTransfer,
				Title:         "test",
			})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("create transfer: got error %v, want %v", err, tt.wantErr)
			}
		})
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
