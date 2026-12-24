package fundraiser_test

import (
	"errors"
	"testing"

	"school-money-posix/backend/internal/database/fundraiser"

	"gorm.io/gorm"
)

func (setup withdrawalSetup) preview(t *testing.T) []fundraiser.SurplusRefundPreview {
	t.Helper()
	previews, err := setup.repo.PreviewSurplusRefunds(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("PreviewSurplusRefunds: %v", err)
	}
	return previews
}

func (setup withdrawalSetup) listSurplusRefunds(t *testing.T) []fundraiser.SurplusRefund {
	t.Helper()
	refunds, err := setup.repo.ListSurplusRefunds(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListSurplusRefunds: %v", err)
	}
	return refunds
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
	if refunds := setup.listSurplusRefunds(t); len(refunds) != 0 {
		t.Fatalf("surplus refunds before closing = %+v, want none", refunds)
	}

	setup.closeTrip(t)

	refunds := setup.listSurplusRefunds(t)
	if len(refunds) != len(want) {
		t.Fatalf("surplus refunds = %+v, want %d", refunds, len(want))
	}
	for i, refund := range refunds {
		if refund.Child.ID != want[i].childID || refund.PaidBy.ID != want[i].payerID || refund.Amount != want[i].amount || refund.CreatedAt.IsZero() {
			t.Fatalf("surplus refund %d = %+v, want %+v", i, refund, want[i])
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

	if _, err := setup.repo.PreviewSurplusRefunds(t.Context(), 999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("PreviewSurplusRefunds error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}
