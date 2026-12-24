package fundraiser_test

import (
	"errors"
	"sync"
	"testing"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func (setup withdrawalSetup) payFor(t *testing.T, childID int64, payer *model.User, amount int64) {
	t.Helper()
	_, err := setup.repo.Pay(t.Context(), payParams(setup.trip, childID, payer.ID, amount))
	if err != nil {
		t.Fatalf("Pay: %v", err)
	}
}

func (setup withdrawalSetup) closeTrip(t *testing.T) *model.Fundraiser {
	t.Helper()
	closed, err := setup.repo.Close(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	return closed
}

func (setup withdrawalSetup) surplusRefunds(t *testing.T) []model.FundraiserSurplusRefund {
	t.Helper()
	refunds, err := gorm.G[model.FundraiserSurplusRefund](setup.db).
		Where("fundraiser_id = ?", setup.trip.ID).
		Order("id").
		Find(t.Context())
	if err != nil {
		t.Fatalf("list surplus refunds: %v", err)
	}
	return refunds
}

func TestCloseRefundsTheSurplusInProportionToWhatWasPaid(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 3000)
	setup.pay(t, setup.otherParent, 1500)
	setup.payFor(t, setup.otherChildID, setup.otherParent, 4500)
	setup.payOut(t, 8000)

	closed := setup.closeTrip(t)

	if closed.ClosedAt == nil {
		t.Fatal("the fundraiser has no closing date")
	}
	refunds := setup.surplusRefunds(t)
	want := []struct {
		childID  int64
		walletID int64
		amount   int64
		details  string
	}{
		{setup.childID, *setup.parent.WalletAccountID, 334, "Surplus refund for Ann Smith"},
		{setup.childID, *setup.otherParent.WalletAccountID, 166, "Surplus refund for Ann Smith"},
		{setup.otherChildID, *setup.otherParent.WalletAccountID, 500, "Surplus refund for Ben Smith"},
	}
	if len(refunds) != len(want) {
		t.Fatalf("surplus refunds = %+v, want %d", refunds, len(want))
	}
	for i, refund := range refunds {
		if refund.ChildID != want[i].childID || refund.Amount != want[i].amount {
			t.Fatalf("surplus refund %d = %+v, want %d for child %d", i, refund, want[i].amount, want[i].childID)
		}
		assertTransfer(t, setup.db, refund.TransferID, setup.trip.AccountID, want[i].walletID, want[i].amount, want[i].details)
	}
	setup.assertWallet(t, setup.parent, walletBalance-3000+334)
	setup.assertWallet(t, setup.otherParent, walletBalance-6000+666)
	setup.assertWallet(t, setup.treasurer, walletBalance+8000)
}

func TestCloseKeepsWhatWasPaidForTheChildren(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 4000)

	setup.closeTrip(t)

	setup.assertTotals(t, 4500, 4000, 0)
	children, err := setup.repo.ListChildren(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 2 || children[0].ID != setup.childID || children[0].PaidAmount != 4500 {
		t.Fatalf("ListChildren = %+v, want 4500 paid for child %d", children, setup.childID)
	}
	setup.assertPaymentRows(t, 1)
}

func TestCloseWithoutSurplusRefundsNothing(t *testing.T) {
	tests := map[string]func(*testing.T, withdrawalSetup){
		"nobody paid": func(*testing.T, withdrawalSetup) {},
		"everything is paid out": func(t *testing.T, setup withdrawalSetup) {
			setup.pay(t, setup.parent, 4500)
			setup.payOut(t, 4500)
		},
		"every payment is withdrawn": func(t *testing.T, setup withdrawalSetup) {
			setup.pay(t, setup.parent, 4500)
			setup.mustWithdraw(t, setup.parent)
		},
	}

	for name, prepare := range tests {
		t.Run(name, func(t *testing.T) {
			setup := setUpWithdrawal(t)
			prepare(t, setup)

			closed := setup.closeTrip(t)

			if closed.ClosedAt == nil {
				t.Fatal("the fundraiser has no closing date")
			}
			if refunds := setup.surplusRefunds(t); len(refunds) != 0 {
				t.Fatalf("surplus refunds = %+v, want none", refunds)
			}
		})
	}
}

func TestCloseSkipsPayersWhoWithdrew(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.pay(t, setup.otherParent, 2500)
	setup.mustWithdraw(t, setup.otherParent)

	setup.closeTrip(t)

	if refunds := setup.surplusRefunds(t); len(refunds) != 1 || refunds[0].Amount != 2000 {
		t.Fatalf("surplus refunds = %+v, want one of 2000", refunds)
	}
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertWallet(t, setup.otherParent, walletBalance)
}

func TestClosedFundraiserMovesNoMoney(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 3000)
	setup.payOut(t, 1000)
	setup.closeTrip(t)

	operations := map[string]func() error{
		"pay": func() error {
			_, err := setup.repo.Pay(t.Context(), payParams(setup.trip, setup.childID, setup.parent.ID, 1000))
			return err
		},
		"withdraw": func() error {
			_, err := setup.withdraw(t, setup.parent)
			return err
		},
		"payout": func() error {
			_, err := setup.repo.CreatePayout(t.Context(), setup.payoutParams(100))
			return err
		},
		"return": func() error {
			_, err := setup.repo.CreateReturn(t.Context(), setup.payoutParams(100))
			return err
		},
		"update": func() error {
			_, err := setup.repo.Update(t.Context(), setup.trip.ID, newFundraiser(setup.trip.ClassID, 100))
			return err
		},
		"close": func() error {
			_, err := setup.repo.Close(t.Context(), setup.trip.ID)
			return err
		},
	}

	for name, operation := range operations {
		if err := operation(); !errors.Is(err, fundraiser.ErrClosed) {
			t.Errorf("%s error = %v, want %v", name, err, fundraiser.ErrClosed)
		}
	}
	setup.assertWallet(t, setup.parent, walletBalance-1000)
	setup.assertWallet(t, setup.treasurer, walletBalance+1000)
	setup.assertTotals(t, 3000, 1000, 0)
}

func TestRemovingChildSkipsClosedFundraisers(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 4000)
	setup.closeTrip(t)
	openFundraiser := createFundraiser(t, setup.repo, setup.trip.ClassID)
	if _, err := setup.repo.Pay(t.Context(), payParams(openFundraiser, setup.childID, setup.parent.ID, 2000)); err != nil {
		t.Fatalf("Pay into the open fundraiser: %v", err)
	}

	setup.removeChildFromClass(t)

	setup.assertWallet(t, setup.parent, walletBalance-4000)
	assertBalance(t, setup.db, openFundraiser.AccountID, 0)
	setup.assertPaymentRows(t, 3)
}

func TestCloseMissingFundraiser(t *testing.T) {
	setup := setUpWithdrawal(t)

	if _, err := setup.repo.Close(t.Context(), 999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("Close error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestPaymentsDuringClosingLeaveNoMoneyBehind(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 1000)

	const workerCount = 10
	payErrs := make([]error, workerCount)
	closeErrs := make([]error, workerCount)
	var workers sync.WaitGroup
	for worker := range workerCount {
		workers.Go(func() {
			_, payErrs[worker] = setup.repo.Pay(t.Context(), payParams(setup.trip, setup.childID, setup.parent.ID, 100))
		})
		workers.Go(func() {
			_, closeErrs[worker] = setup.repo.Close(t.Context(), setup.trip.ID)
		})
	}
	workers.Wait()

	closings := 0
	for worker := range workerCount {
		if err := payErrs[worker]; err != nil && !errors.Is(err, fundraiser.ErrClosed) {
			t.Errorf("Pay error = %v, want none or %v", err, fundraiser.ErrClosed)
		}
		switch err := closeErrs[worker]; {
		case err == nil:
			closings++
		case !errors.Is(err, fundraiser.ErrClosed):
			t.Errorf("Close error = %v, want none or %v", err, fundraiser.ErrClosed)
		}
	}
	if closings != 1 {
		t.Fatalf("%d closings succeeded, want 1", closings)
	}
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertFundraiserAccount(t, 0)
}
