package fundraiser_test

import (
	"errors"
	"sync"
	"testing"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/ledger"
)

type listedChild struct {
	id         int64
	paidAmount int64
	hasLeft    bool
}

func (setup withdrawalSetup) assertChildren(t *testing.T, want ...listedChild) {
	t.Helper()
	children, err := setup.repo.ListChildren(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != len(want) {
		t.Fatalf("ListChildren = %+v, want %+v", children, want)
	}
	for i, child := range children {
		if got := (listedChild{child.ID, child.PaidAmount, child.HasLeft}); got != want[i] {
			t.Fatalf("ListChildren[%d] = %+v, want %+v", i, got, want[i])
		}
	}
	trip, err := setup.repo.GetForUser(t.Context(), setup.trip.ID, setup.treasurer.ID)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if trip.ChildrenCount != int64(len(want)) {
		t.Fatalf("children count = %d, want the %d listed", trip.ChildrenCount, len(want))
	}
}

func TestChildWhoLeavesWhileMoneyIsPaidOutKeepsItsPayments(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payFor(t, setup.otherChildID, setup.otherParent, 1500)
	setup.payOut(t, 1000)

	setup.removeChildFromClass(t)

	setup.assertWallet(t, setup.parent, walletBalance-4500)
	setup.assertPaymentRows(t, 2)
	setup.assertTotals(t, 6000, 1000, 5000)
	setup.assertChildren(t, listedChild{setup.childID, 4500, true}, listedChild{setup.otherChildID, 1500, false})

	setup.closeTrip(t)

	setup.assertWallet(t, setup.parent, walletBalance-4500+3750)
	setup.assertWallet(t, setup.otherParent, walletBalance-1500+1250)
	setup.assertFundraiserAccount(t, 0)
	setup.assertChildren(t, listedChild{setup.childID, 4500, true}, listedChild{setup.otherChildID, 1500, false})
}

func TestLeavingRefundsOnlyFundraisersWithoutPaidOutMoney(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 1000)
	other := createFundraiser(t, setup.repo, setup.trip.ClassID)
	if _, err := setup.repo.Pay(t.Context(), payParams(other, setup.childID, setup.parent.ID, 2000)); err != nil {
		t.Fatalf("Pay into the other fundraiser: %v", err)
	}

	setup.removeChildFromClass(t)

	setup.assertWallet(t, setup.parent, walletBalance-4500)
	setup.assertFundraiserAccount(t, 3500)
	assertBalance(t, setup.db, other.AccountID, 0)
}

func TestChildWhoLeftIsListedOnlyWithMoneyInTheFundraiser(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)

	setup.removeChildFromClass(t)

	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertChildren(t, listedChild{setup.otherChildID, 0, false})
}

func TestChildWhoComesBackIsNoLongerMarkedAsLeft(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.payOut(t, 1000)
	setup.removeChildFromClass(t)

	joinClass(t, setup.db, setup.childID, setup.trip.ClassID, setup.parent.ID, nil)
	setup.assertChildren(t, listedChild{setup.childID, 2000, true}, listedChild{setup.otherChildID, 0, false})

	if err := class.NewClassRepository(setup.db).ApproveJoinRequest(t.Context(), setup.trip.ClassID, setup.childID); err != nil {
		t.Fatalf("ApproveJoinRequest: %v", err)
	}
	setup.assertChildren(t, listedChild{setup.childID, 2000, false}, listedChild{setup.otherChildID, 0, false})
}

func TestLeavingDuringPayoutEitherRefundsOrKeepsThePayment(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)

	var payoutErr, leavingErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		_, payoutErr = setup.repo.CreatePayout(t.Context(), setup.payoutParams(1000))
	})
	wg.Go(func() {
		leavingErr = class.NewClassRepository(setup.db).RemoveChild(t.Context(), setup.trip.ClassID, setup.childID)
	})
	wg.Wait()

	if leavingErr != nil {
		t.Fatalf("RemoveChild: %v", leavingErr)
	}
	switch {
	case payoutErr == nil:
		setup.assertTotals(t, 4500, 1000, 3500)
		setup.assertWallet(t, setup.parent, walletBalance-4500)
	case errors.Is(payoutErr, ledger.ErrInsufficientFunds):
		setup.assertTotals(t, 0, 0, 0)
		setup.assertWallet(t, setup.parent, walletBalance)
	default:
		t.Fatalf("CreatePayout: %v", payoutErr)
	}
}
