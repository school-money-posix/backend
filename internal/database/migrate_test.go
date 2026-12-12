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
			name:     "external account can go negative",
			accounts: []model.Account{{Kind: model.AccountKindExternal, Balance: -1}},
		},
		{
			name:     "only one external account",
			accounts: []model.Account{{Kind: model.AccountKindExternal}, {Kind: model.AccountKindExternal}},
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
				if err = createAccount(t, db, a); err != nil {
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
		from    int64
		to      int64
		amount  int64
		wantErr error
	}{
		{name: "valid", from: 1, to: 2, amount: 1},
		{name: "amount must be positive", from: 1, to: 2, amount: 0, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "accounts must differ", from: 1, to: 1, amount: 1, wantErr: gorm.ErrCheckConstraintViolated},
		{name: "account must exist", from: 1, to: 99, amount: 1, wantErr: gorm.ErrForeignKeyViolated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := dbtest.DB(t)
			for range 2 {
				if err := createAccount(t, db, model.Account{}); err != nil {
					t.Fatalf("create account: %v", err)
				}
			}

			err := gorm.G[model.Transfer](db).Create(t.Context(), &model.Transfer{
				FromAccountID: tt.from,
				ToAccountID:   tt.to,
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

func createAccount(t *testing.T, db *gorm.DB, a model.Account) error {
	t.Helper()
	if a.IBAN == "" {
		a.IBAN = util.NewIBAN()
	}
	return gorm.G[model.Account](db).Create(t.Context(), &a)
}
