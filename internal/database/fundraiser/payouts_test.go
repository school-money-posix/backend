package fundraiser_test

import (
	"errors"
	"sync"
	"testing"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func (setup withdrawalSetup) payoutParams(amount int64) fundraiser.PayoutParams {
	return fundraiser.PayoutParams{
		FundraiserID: setup.trip.ID,
		TreasurerID:  setup.treasurer.ID,
		Amount:       amount,
		Title:        "Theatre deposit",
	}
}

func (setup withdrawalSetup) payOut(t *testing.T, amount int64) *model.FundraiserPayout {
	t.Helper()
	payout, err := setup.repo.CreatePayout(t.Context(), setup.payoutParams(amount))
	if err != nil {
		t.Fatalf("CreatePayout: %v", err)
	}
	return payout
}

func (setup withdrawalSetup) returnMoney(t *testing.T, amount int64) *model.FundraiserPayout {
	t.Helper()
	returned, err := setup.repo.CreateReturn(t.Context(), setup.payoutParams(amount))
	if err != nil {
		t.Fatalf("CreateReturn: %v", err)
	}
	return returned
}

func (setup withdrawalSetup) assertTotals(t *testing.T, collected, paidOut, balance int64) {
	t.Helper()
	trip, err := setup.repo.GetForUser(t.Context(), setup.trip.ID, setup.parent.ID)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if trip.CollectedAmount != collected || trip.PaidOutAmount != paidOut || trip.Account.Balance != balance {
		t.Fatalf(
			"fundraiser = %d collected, %d paid out, %d in the account, want %d, %d and %d",
			trip.CollectedAmount, trip.PaidOutAmount, trip.Account.Balance,
			collected, paidOut, balance,
		)
	}
}

func TestPayoutMovesMoneyToTheWalletOfTheTreasurer(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)

	payout := setup.payOut(t, 3000)

	if payout.Amount != 3000 || payout.CreatedAt.IsZero() {
		t.Fatalf("payout = %+v, want 3000 with a date", payout)
	}
	assertTransfer(t, setup.db, payout.TransferID, setup.trip.AccountID, *setup.treasurer.WalletAccountID, 3000, "Theatre deposit")
	setup.assertWallet(t, setup.treasurer, walletBalance+3000)
	setup.assertTotals(t, 4500, 3000, 1500)
}

func TestReturnPutsPaidOutMoneyBack(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 3000)

	returned := setup.returnMoney(t, 1000)

	if returned.Amount != -1000 {
		t.Fatalf("returned amount = %d, want -1000", returned.Amount)
	}
	assertTransfer(t, setup.db, returned.TransferID, *setup.treasurer.WalletAccountID, setup.trip.AccountID, 1000, "Theatre deposit")
	setup.assertWallet(t, setup.treasurer, walletBalance+2000)
	setup.assertTotals(t, 4500, 2000, 2500)
}

func TestListPayoutsShowsPayoutsAndReturnsOfOneFundraiser(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	payout := setup.payOut(t, 3000)
	returned := setup.returnMoney(t, 1000)
	otherFundraiser := createFundraiser(t, setup.repo, setup.trip.ClassID)

	payouts, err := setup.repo.ListPayouts(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListPayouts: %v", err)
	}
	if len(payouts) != 2 || payouts[0].ID != returned.ID || payouts[1].ID != payout.ID {
		t.Fatalf("ListPayouts = %+v, want the return and then the payout", payouts)
	}
	if payouts[0].Amount != -1000 || payouts[1].Amount != 3000 || payouts[1].Transfer.Details != "Theatre deposit" {
		t.Fatalf("ListPayouts = %+v, want -1000 and 3000 with their titles", payouts)
	}

	payouts, err = setup.repo.ListPayouts(t.Context(), otherFundraiser.ID)
	if err != nil {
		t.Fatalf("ListPayouts of another fundraiser: %v", err)
	}
	if len(payouts) != 0 {
		t.Fatalf("ListPayouts of another fundraiser = %+v, want none", payouts)
	}
}

func TestPayoutNeedsTheMoneyInTheFundraiserAccount(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)

	_, err := setup.repo.CreatePayout(t.Context(), setup.payoutParams(4501))

	if !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("CreatePayout error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}
	setup.assertWallet(t, setup.treasurer, walletBalance)
	setup.assertTotals(t, 4500, 0, 4500)
}

func TestReturnIsLimitedToWhatIsPaidOut(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 3000)
	setup.returnMoney(t, 1000)

	_, err := setup.repo.CreateReturn(t.Context(), setup.payoutParams(2001))

	if !errors.Is(err, fundraiser.ErrReturnExceedsPaidOut) {
		t.Fatalf("CreateReturn error = %v, want %v", err, fundraiser.ErrReturnExceedsPaidOut)
	}
	setup.assertTotals(t, 4500, 2000, 2500)

	setup.returnMoney(t, 2000)

	setup.assertWallet(t, setup.treasurer, walletBalance)
	setup.assertTotals(t, 4500, 0, 4500)
}

func TestReturnNeedsTheMoneyInTheWallet(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 3000)
	_, err := ledger.New(setup.db).Withdraw(t.Context(), *setup.treasurer.WalletAccountID, walletBalance+1000, "External transfer")
	if err != nil {
		t.Fatalf("empty the wallet: %v", err)
	}

	_, err = setup.repo.CreateReturn(t.Context(), setup.payoutParams(2001))

	if !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("CreateReturn error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}
	setup.assertWallet(t, setup.treasurer, 2000)
	setup.assertTotals(t, 4500, 3000, 1500)
}

func TestPayoutOpensAMissingWallet(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	treasurerID := createUser(t, setup.db)
	params := setup.payoutParams(3000)
	params.TreasurerID = treasurerID

	if _, err := setup.repo.CreatePayout(t.Context(), params); err != nil {
		t.Fatalf("CreatePayout: %v", err)
	}

	treasurer, err := gorm.G[model.User](setup.db).
		Where("id = ?", treasurerID).
		First(t.Context())
	if err != nil {
		t.Fatalf("get treasurer: %v", err)
	}
	if treasurer.WalletAccountID == nil {
		t.Fatal("the treasurer still has no wallet")
	}
	setup.assertWallet(t, &treasurer, 3000)
}

func TestPayoutAndReturnOfMissingFundraiser(t *testing.T) {
	setup := setUpWithdrawal(t)
	params := setup.payoutParams(100)
	params.FundraiserID = 999

	if _, err := setup.repo.CreatePayout(t.Context(), params); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("CreatePayout error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
	if _, err := setup.repo.CreateReturn(t.Context(), params); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("CreateReturn error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestConcurrentReturnsPutTheMoneyBackOnce(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 3000)

	const workerCount = 10
	errs := make([]error, workerCount)
	var workers sync.WaitGroup
	for worker := range workerCount {
		workers.Go(func() {
			_, errs[worker] = setup.repo.CreateReturn(t.Context(), setup.payoutParams(3000))
		})
	}
	workers.Wait()

	succeeded := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, fundraiser.ErrReturnExceedsPaidOut):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d returns succeeded, want 1", succeeded)
	}
	setup.assertWallet(t, setup.treasurer, walletBalance)
	setup.assertTotals(t, 4500, 0, 4500)
}

func TestLoweringAmountWaitsForPaidOutMoneyToComeBack(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 4000)

	_, err := setup.repo.Update(t.Context(), setup.trip.ID, newFundraiser(setup.trip.ClassID, 3000))

	if !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("Update error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}
	trip, err := setup.repo.GetForUser(t.Context(), setup.trip.ID, setup.parent.ID)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if trip.AmountPerChild != 4500 {
		t.Fatalf("amount per child = %d, want 4500 still", trip.AmountPerChild)
	}
	setup.assertTotals(t, 4500, 4000, 500)

	setup.returnMoney(t, 1000)
	setup.changeAmountPerChild(t, 3000)

	setup.assertWallet(t, setup.parent, walletBalance-3000)
	setup.assertTotals(t, 3000, 3000, 0)
}

func TestRemovingChildWaitsForPaidOutMoneyToComeBack(t *testing.T) {
	setup := setUpWithdrawal(t)
	setup.pay(t, setup.parent, 4500)
	setup.payOut(t, 4000)

	err := class.NewClassRepository(setup.db).RemoveChild(t.Context(), setup.trip.ClassID, setup.childID)

	if !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("RemoveChild error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}
	if members := count(t, setup.db, "class_memberships"); members != 2 {
		t.Fatalf("class_memberships = %d, want both children still in the class", members)
	}
	setup.assertTotals(t, 4500, 4000, 500)

	setup.returnMoney(t, 4000)
	setup.removeChildFromClass(t)

	setup.assertWallet(t, setup.parent, walletBalance)
	setup.assertFundraiserAccount(t, 0)
}
