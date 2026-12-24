package fundraiser_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

func (setup withdrawalSetup) payFor(t *testing.T, childID int64, payer *model.User, amount int64) {
	t.Helper()
	_, err := setup.repo.Pay(t.Context(), payParams(setup.trip, childID, payer.ID, amount))
	if err != nil {
		t.Fatalf("Pay: %v", err)
	}
}

func (setup withdrawalSetup) closeTrip(t *testing.T) *fundraisermodel.Fundraiser {
	t.Helper()
	closed, err := setup.repo.Close(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	return closed
}

func (setup withdrawalSetup) closingRefunds(t *testing.T) []fundraisermodel.Payment {
	t.Helper()
	refunds, err := gorm.G[fundraisermodel.Payment](setup.db).
		Where("fundraiser_id = ? AND is_closing_refund", setup.trip.ID).
		Order("id").
		Find(t.Context())
	if err != nil {
		t.Fatalf("list closing refunds: %v", err)
	}
	return refunds
}

func TestCloseRefundsWhatIsLeftInProportionToWhatWasPaid(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 3000)
	setup.pay(t, setup.otherParent, 1500)
	setup.payFor(t, setup.otherChildID, setup.otherParent, 4500)
	setup.payOut(t, 8000)

	closed := setup.closeTrip(t)

	if closed.ClosedAt == nil {
		t.Fatal("the fundraiser has no closing date")
	}
	refunds := setup.closingRefunds(t)
	want := []struct {
		childID  int64
		walletID int64
		amount   int64
		details  string
	}{
		{setup.childID, *setup.parent.WalletAccountID, 334, "Closing refund for Ann Smith"},
		{setup.childID, *setup.otherParent.WalletAccountID, 166, "Closing refund for Ann Smith"},
		{setup.otherChildID, *setup.otherParent.WalletAccountID, 500, "Closing refund for Ben Smith"},
	}
	if len(refunds) != len(want) {
		t.Fatalf("closing refunds = %+v, want %d", refunds, len(want))
	}
	for i, refund := range refunds {
		if refund.ChildID != want[i].childID || refund.Amount != -want[i].amount {
			t.Fatalf("closing refund %d = %+v, want %d for child %d", i, refund, want[i].amount, want[i].childID)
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
	setup.assertPaymentRows(t, 2)
}

func TestCloseWithNothingLeftRefundsNothing(t *testing.T) {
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
			if refunds := setup.closingRefunds(t); len(refunds) != 0 {
				t.Fatalf("closing refunds = %+v, want none", refunds)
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

	if refunds := setup.closingRefunds(t); len(refunds) != 1 || refunds[0].Amount != -2000 {
		t.Fatalf("closing refunds = %+v, want one of -2000", refunds)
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
	setup.assertPaymentRows(t, 4)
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

func (setup withdrawalSetup) preview(t *testing.T) []fundraiser.ClosingRefundPreview {
	t.Helper()
	previews, err := setup.repo.PreviewClosingRefunds(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("PreviewClosingRefunds: %v", err)
	}
	return previews
}

func TestClosingRefundsWhatThePreviewShowed(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 3000)
	setup.pay(t, setup.otherParent, 1500)
	setup.payFor(t, setup.otherChildID, setup.otherParent, 4500)
	setup.payOut(t, 8000)

	previews := setup.preview(t)

	want := []struct {
		childID, payerID, paidAmount, amount int64
	}{
		{setup.childID, setup.parent.ID, 3000, 334},
		{setup.childID, setup.otherParent.ID, 1500, 166},
		{setup.otherChildID, setup.otherParent.ID, 4500, 500},
	}
	if len(previews) != len(want) {
		t.Fatalf("previews = %+v, want %d", previews, len(want))
	}
	for i, preview := range previews {
		if preview.Child.ID != want[i].childID || preview.PaidBy.ID != want[i].payerID || preview.PaidAmount != want[i].paidAmount || preview.Amount != want[i].amount {
			t.Fatalf("preview %d = %+v, want %+v", i, preview, want[i])
		}
	}
	setup.assertTotals(t, 9000, 8000, 1000)

	setup.closeTrip(t)

	payments, err := setup.repo.ListPayments(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListPayments: %v", err)
	}
	if len(payments) != 6 {
		t.Fatalf("ListPayments = %+v, want 3 closing refunds and 3 payments", payments)
	}
	slices.Reverse(payments)
	for i, payment := range payments[:3] {
		if payment.IsClosingRefund {
			t.Fatalf("payment %d = %+v, want no closing refund", i, payment)
		}
	}
	for i, refund := range payments[3:] {
		if !refund.IsClosingRefund || refund.Child.ID != want[i].childID || refund.PaidBy.ID != want[i].payerID || refund.Amount != -want[i].amount {
			t.Fatalf("closing refund %d = %+v, want %+v", i, refund, want[i])
		}
	}
}

func TestPreviewLeavesOutPayersWhoGetNothing(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.pay(t, setup.otherParent, 2500)
	setup.mustWithdraw(t, setup.otherParent)

	previews := setup.preview(t)
	if len(previews) != 1 || previews[0].PaidBy.ID != setup.parent.ID || previews[0].Amount != 2000 {
		t.Fatalf("previews = %+v, want 2000 for User %d", previews, setup.parent.ID)
	}

	setup.payOut(t, 2000)

	if previews := setup.preview(t); len(previews) != 0 {
		t.Fatalf("previews with everything paid out = %+v, want none", previews)
	}
}

func TestPreviewOfMissingFundraiser(t *testing.T) {
	setup := setUpWithdrawal(t)

	if _, err := setup.repo.PreviewClosingRefunds(t.Context(), 999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("PreviewClosingRefunds error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}
