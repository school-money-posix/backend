package fundraiser_test

import (
	"errors"
	"sync"
	"testing"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

const walletBalance = 10000

type withdrawalSetup struct {
	db          *gorm.DB
	repo        fundraiser.FundraiserRepository
	trip        *model.Fundraiser
	childID     int64
	parent      *model.User
	otherParent *model.User
	treasurer   *model.User
}

func setUpWithdrawal(t *testing.T) withdrawalSetup {
	t.Helper()
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	treasurer := createPayer(t, db, walletBalance)
	parent := createPayer(t, db, walletBalance)
	otherParent := createPayer(t, db, walletBalance)
	trip := createFundraiser(t, repo, createClass(t, db, treasurer.ID))
	childID := createChild(t, db, parent.ID, "Ann")
	joinClass(t, db, childID, trip.ClassID, parent.ID, &startDate)
	otherChildID := createChild(t, db, otherParent.ID, "Ben")
	joinClass(t, db, otherChildID, trip.ClassID, otherParent.ID, &startDate)
	return withdrawalSetup{
		db:          db,
		repo:        repo,
		trip:        trip,
		childID:     childID,
		parent:      parent,
		otherParent: otherParent,
		treasurer:   treasurer,
	}
}

func (setup withdrawalSetup) pay(t *testing.T, payer *model.User, amount int64) {
	t.Helper()
	_, err := setup.repo.Pay(t.Context(), payParams(setup.trip, setup.childID, payer.ID, amount))
	if err != nil {
		t.Fatalf("Pay: %v", err)
	}
}

func (setup withdrawalSetup) withdraw(t *testing.T, payer *model.User) (*fundraiser.WithdrawResult, error) {
	t.Helper()
	return setup.repo.Withdraw(t.Context(), fundraiser.WithdrawParams{
		FundraiserID: setup.trip.ID,
		ChildID:      setup.childID,
		PaidByID:     payer.ID,
	})
}

func (setup withdrawalSetup) mustWithdraw(t *testing.T, payer *model.User) *fundraiser.WithdrawResult {
	t.Helper()
	withdrawal, err := setup.withdraw(t, payer)
	if err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	return withdrawal
}

func (setup withdrawalSetup) changeAmountPerChild(t *testing.T, amount int64) {
	t.Helper()
	_, err := setup.repo.Update(t.Context(), setup.trip.ID, newFundraiser(setup.trip.ClassID, amount))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
}

func (setup withdrawalSetup) removeChildFromClass(t *testing.T) {
	t.Helper()
	err := class.NewClassRepository(setup.db).RemoveChild(t.Context(), setup.trip.ClassID, setup.childID)
	if err != nil {
		t.Fatalf("RemoveChild: %v", err)
	}
}

func (setup withdrawalSetup) transfer(t *testing.T, fromAccountID, toAccountID, amount int64) {
	t.Helper()
	_, err := ledger.New(setup.db).Transfer(t.Context(), ledger.TransferParams{
		FromAccountID: fromAccountID,
		ToAccountID:   toAccountID,
		Amount:        amount,
		Kind:          model.TransferKindTransfer,
		Title:         "Theatre deposit",
	})
	if err != nil {
		t.Fatalf("Transfer: %v", err)
	}
}

func (setup withdrawalSetup) assertWallet(t *testing.T, owner *model.User, want int64) {
	t.Helper()
	assertBalance(t, setup.db, *owner.WalletAccountID, want)
}

func (setup withdrawalSetup) assertFundraiserAccount(t *testing.T, want int64) {
	t.Helper()
	assertBalance(t, setup.db, setup.trip.AccountID, want)
}

func (setup withdrawalSetup) assertPaymentRows(t *testing.T, want int64) {
	t.Helper()
	if rows := count(t, setup.db, "fundraiser_payments"); rows != want {
		t.Fatalf("fundraiser_payments = %d, want %d", rows, want)
	}
}

func TestWithdrawGivesBackEverythingTheParentPaidForTheChild(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 1000)
	setup.pay(t, setup.parent, 2000)

	withdrawal := setup.mustWithdraw(t, setup.parent)

	if withdrawal.Amount != -3000 {
		t.Fatalf("withdrawn amount = %d, want -3000", withdrawal.Amount)
	}
	if withdrawal.PaidAmount != 0 {
		t.Fatalf("paid for the child after the withdrawal = %d, want 0", withdrawal.PaidAmount)
	}
	if withdrawal.Child.ID != setup.childID || withdrawal.PaidBy.ID != setup.parent.ID {
		t.Fatalf("withdrawal = %+v, want Child %d and parent %d loaded", withdrawal, setup.childID, setup.parent.ID)
	}
	if withdrawal.Fundraiser.ID != setup.trip.ID || withdrawal.Fundraiser.AmountPerChild != 4500 {
		t.Fatalf("withdrawal Fundraiser = %+v, want Fundraiser %d loaded", withdrawal.Fundraiser, setup.trip.ID)
	}

	wallet := *setup.parent.WalletAccountID
	assertTransfer(t, setup.db, withdrawal.TransferID, setup.trip.AccountID, wallet, 3000, "Withdrawal for Ann Smith")
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertFundraiserAccount(t, 0)

	payments, err := setup.repo.ListPayments(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListPayments: %v", err)
	}
	if len(payments) != 3 || payments[0].ID != withdrawal.ID {
		t.Fatalf("payments = %+v, want both payments kept and the withdrawal on top", payments)
	}
	if payments[0].Amount != -3000 || payments[0].PaidBy.ID != setup.parent.ID {
		t.Fatalf("listed withdrawal = %+v, want -3000 given back to parent %d", payments[0], setup.parent.ID)
	}

	children, err := setup.repo.ListChildren(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 2 || children[0].ID != setup.childID || children[0].PaidAmount != 0 {
		t.Fatalf("children = %+v, want Child %d unpaid on the fundraiser page", children, setup.childID)
	}
}

func TestWithdrawLeavesTheMoneyOfOtherParents(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.pay(t, setup.otherParent, 2500)

	withdrawal := setup.mustWithdraw(t, setup.parent)

	if withdrawal.Amount != -2000 || withdrawal.PaidAmount != 2500 {
		t.Fatalf("Withdraw = %d with %d still paid, want -2000 with 2500 still paid", withdrawal.Amount, withdrawal.PaidAmount)
	}
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertWallet(t, setup.otherParent, walletBalance-2500)
	setup.assertFundraiserAccount(t, 2500)

	withdrawal = setup.mustWithdraw(t, setup.otherParent)

	if withdrawal.Amount != -2500 || withdrawal.PaidAmount != 0 {
		t.Fatalf("Withdraw for someone else's child = %d with %d still paid, want -2500 with nothing paid", withdrawal.Amount, withdrawal.PaidAmount)
	}
	setup.assertWallet(t, setup.otherParent, walletBalance)
	setup.assertFundraiserAccount(t, 0)
}

func TestWithdrawAfterRefundGivesBackWhatIsLeft(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.pay(t, setup.otherParent, 2500)
	setup.changeAmountPerChild(t, 3000)

	withdrawal := setup.mustWithdraw(t, setup.parent)

	if withdrawal.Amount != -1333 || withdrawal.PaidAmount != 1667 {
		t.Fatalf("Withdraw = %d with %d still paid, want -1333 with 1667 still paid", withdrawal.Amount, withdrawal.PaidAmount)
	}
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertWallet(t, setup.otherParent, walletBalance-1667)
	setup.assertFundraiserAccount(t, 1667)
}

func TestLoweringAmountAfterWithdrawalRefundsOnlyWhoStillPaid(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.pay(t, setup.otherParent, 2500)
	setup.mustWithdraw(t, setup.parent)

	setup.changeAmountPerChild(t, 2000)

	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertWallet(t, setup.otherParent, walletBalance-2000)
	setup.assertFundraiserAccount(t, 2000)
	setup.assertPaymentRows(t, 4)
}

func TestRemovingChildAfterWithdrawalRefundsOnlyWhoStillPaid(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 2000)
	setup.pay(t, setup.otherParent, 2500)
	setup.mustWithdraw(t, setup.parent)

	setup.removeChildFromClass(t)

	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertWallet(t, setup.otherParent, walletBalance)
	setup.assertFundraiserAccount(t, 0)
	setup.assertPaymentRows(t, 4)
}

func TestWithdrawWhenTheParentHasNothingLeft(t *testing.T) {
	tests := map[string]func(t *testing.T, setup withdrawalSetup){
		"never paid": func(*testing.T, withdrawalSetup) {},
		"only another parent paid": func(t *testing.T, setup withdrawalSetup) {
			setup.pay(t, setup.otherParent, 4500)
		},
		"already withdrawn": func(t *testing.T, setup withdrawalSetup) {
			setup.pay(t, setup.parent, 4500)
			setup.mustWithdraw(t, setup.parent)
		},
		"child removed from the class": func(t *testing.T, setup withdrawalSetup) {
			setup.pay(t, setup.parent, 4500)
			setup.removeChildFromClass(t)
		},
	}

	for name, prepare := range tests {
		t.Run(name, func(t *testing.T) {
			setup := setUpWithdrawal(t)
			prepare(t, setup)
			rowsBefore := count(t, setup.db, "fundraiser_payments")

			_, err := setup.withdraw(t, setup.parent)

			if !errors.Is(err, fundraiser.ErrNothingToWithdraw) {
				t.Fatalf("Withdraw error = %v, want %v", err, fundraiser.ErrNothingToWithdraw)
			}
			setup.assertPaymentRows(t, rowsBefore)
		})
	}
}

func TestWithdrawWaitsForPaidOutMoneyToComeBack(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	treasurerWallet := *setup.treasurer.WalletAccountID
	setup.transfer(t, setup.trip.AccountID, treasurerWallet, 4000)

	_, err := setup.withdraw(t, setup.parent)

	if !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("Withdraw error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}
	setup.assertWallet(t, setup.parent, walletBalance-4500)
	setup.assertFundraiserAccount(t, 500)
	setup.assertPaymentRows(t, 1)

	setup.transfer(t, treasurerWallet, setup.trip.AccountID, 4000)

	withdrawal := setup.mustWithdraw(t, setup.parent)

	if withdrawal.Amount != -4500 {
		t.Fatalf("withdrawn amount after the money came back = %d, want -4500", withdrawal.Amount)
	}
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertWallet(t, setup.treasurer, walletBalance)
	setup.assertFundraiserAccount(t, 0)
}

func TestWithdrawFromMissingFundraiser(t *testing.T) {
	setup := setUpWithdrawal(t)

	_, err := setup.repo.Withdraw(t.Context(), fundraiser.WithdrawParams{
		FundraiserID: 999,
		ChildID:      setup.childID,
		PaidByID:     setup.parent.ID,
	})

	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("Withdraw error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestConcurrentWithdrawalsGiveTheMoneyBackOnce(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)

	const workerCount = 10
	errs := make([]error, workerCount)
	var workers sync.WaitGroup
	for worker := range workerCount {
		workers.Go(func() {
			_, errs[worker] = setup.withdraw(t, setup.parent)
		})
	}
	workers.Wait()

	succeeded := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, fundraiser.ErrNothingToWithdraw):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d withdrawals succeeded, want 1", succeeded)
	}
	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertFundraiserAccount(t, 0)
}
