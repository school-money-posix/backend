package ledger_test

import (
	"errors"
	"sync"
	"testing"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/ledger"
)

func TestConcurrentSpendingNeverOverdraws(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)
	payer, payee := newAccount(t, db), newAccount(t, db)
	const balance, workers, amount = 1000, 50, 30
	if _, err := l.Deposit(t.Context(), payer, balance, "top-up"); err != nil {
		t.Fatalf("Deposit: %v", err)
	}

	errs := runConcurrently(workers, func(i int) error {
		if i%2 == 0 {
			_, err := l.Transfer(t.Context(), transferParams(payer, payee, amount))
			return err
		}
		_, err := l.Withdraw(t.Context(), payer, amount, "out")
		return err
	})

	succeeded := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ledger.ErrInsufficientFunds):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if want := balance / amount; succeeded != want {
		t.Errorf("%d payments succeeded, want %d", succeeded, want)
	}
	assertBalance(t, db, payer, balance%amount)
	assertTransferCount(t, db, 1+succeeded)
	assertLedgerConsistent(t, db)
}

func TestConcurrentTransfersDoNotDeadlock(t *testing.T) {
	tests := []struct {
		name     string
		accounts int
		routes   [][2]int
	}{
		{name: "opposite directions", accounts: 2, routes: [][2]int{{0, 1}, {1, 0}}},
		{name: "ring of three", accounts: 3, routes: [][2]int{{0, 1}, {1, 2}, {2, 0}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := dbtest.DB(t)
			l := ledger.New(db)
			const balance, workers, rounds = 1000, 30, 10
			ids := make([]int64, tt.accounts)
			for i := range ids {
				ids[i] = newAccount(t, db)
				if _, err := l.Deposit(t.Context(), ids[i], balance, "top-up"); err != nil {
					t.Fatalf("Deposit: %v", err)
				}
			}

			errs := runConcurrently(workers, func(i int) error {
				route := tt.routes[i%len(tt.routes)]
				for range rounds {
					if _, err := l.Transfer(t.Context(), transferParams(ids[route[0]], ids[route[1]], 1)); err != nil {
						return err
					}
				}
				return nil
			})

			for _, err := range errs {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
			}
			for _, id := range ids {
				assertBalance(t, db, id, balance)
			}
			assertTransferCount(t, db, tt.accounts+workers*rounds)
			assertLedgerConsistent(t, db)
		})
	}
}

func TestConcurrentDepositsAreAllRecorded(t *testing.T) {
	db := dbtest.DB(t)
	l := ledger.New(db)
	const accounts, workers, amount = 5, 50, 10
	ids := make([]int64, accounts)
	for i := range ids {
		ids[i] = newAccount(t, db)
	}

	errs := runConcurrently(workers, func(i int) error {
		_, err := l.Deposit(t.Context(), ids[i%accounts], amount, "top-up")
		return err
	})

	for _, err := range errs {
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	}
	for _, id := range ids {
		assertBalance(t, db, id, workers/accounts*amount)
	}
	assertBalance(t, db, externalAccount(t, db), -workers*amount)
	assertTransferCount(t, db, workers)
	assertLedgerConsistent(t, db)
}

func runConcurrently(n int, fn func(i int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = fn(i)
		})
	}
	close(start)
	wg.Wait()
	return errs
}
