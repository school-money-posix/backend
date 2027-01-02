package fundraiser_test

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"

	"school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

const externalIBAN = "PL61109010140000071219812874"

type moneyFlow struct {
	db        *gorm.DB
	repo      fundraiser.FundraiserRepository
	wallets   wallet.WalletRepository
	trip      *fundraisermodel.Fundraiser
	treasurer *model.User
	toppedUp  int64
	sentOut   int64
}

func setUpMoneyFlow(t *testing.T, amountPerChild int64) *moneyFlow {
	t.Helper()
	db := dbtest.DB(t)
	flow := &moneyFlow{db: db, repo: fundraiser.NewFundraiserRepository(db), wallets: wallet.NewWalletRepository(db)}
	flow.treasurer = flow.newUser(t)
	trip, err := flow.repo.Create(t.Context(), newFundraiser(createClass(t, db, flow.treasurer.ID), amountPerChild))
	if err != nil {
		t.Fatalf("create fundraiser: %v", err)
	}
	flow.trip = trip
	return flow
}

func (flow *moneyFlow) newUser(t *testing.T) *model.User {
	t.Helper()
	users++
	u, err := user.NewUserRepository(flow.db).Create(t.Context(), user.CreateUserParams{
		FirstName:    "Pay",
		LastName:     "Er",
		Email:        fmt.Sprintf("user%d@example.com", users),
		PasswordHash: "hash",
	})
	if err != nil {
		t.Fatalf("create user with a wallet: %v", err)
	}
	return u
}

func (flow *moneyFlow) addChild(t *testing.T, parent *model.User, name string) int64 {
	t.Helper()
	childID := createChild(t, flow.db, parent.ID, name)
	joinClass(t, flow.db, childID, flow.trip.ClassID, parent.ID, &startDate)
	return childID
}

func (flow *moneyFlow) addExternalAccount(t *testing.T, owner *model.User) {
	t.Helper()
	err := flow.db.
		Model(&model.User{}).
		Where("id = ?", owner.ID).
		Update("external_iban", externalIBAN).
		Error
	if err != nil {
		t.Fatalf("set external account: %v", err)
	}
}

func (flow *moneyFlow) topUp(t *testing.T, owner *model.User, amount int64) {
	t.Helper()
	if _, err := flow.wallets.Deposit(t.Context(), owner.ID, amount, "Wallet top-up", "BLIK"); err != nil {
		t.Fatalf("Deposit: %v", err)
	}
	flow.toppedUp += amount
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) sendOut(t *testing.T, owner *model.User, amount int64) {
	t.Helper()
	if _, err := flow.wallets.TransferToExternalAccount(t.Context(), owner.ID, amount, "Rent"); err != nil {
		t.Fatalf("TransferToExternalAccount: %v", err)
	}
	flow.sentOut += amount
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) pay(t *testing.T, childID int64, payer *model.User, amount int64) {
	t.Helper()
	if _, err := flow.repo.Pay(t.Context(), payParams(flow.trip, childID, payer.ID, amount)); err != nil {
		t.Fatalf("Pay: %v", err)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) withdrawParams(childID int64, payer *model.User) fundraiser.WithdrawParams {
	return fundraiser.WithdrawParams{FundraiserID: flow.trip.ID, ChildID: childID, PaidByID: payer.ID}
}

func (flow *moneyFlow) withdraw(t *testing.T, childID int64, payer *model.User) {
	t.Helper()
	if _, err := flow.repo.Withdraw(t.Context(), flow.withdrawParams(childID, payer)); err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) payoutParams(amount int64) fundraiser.PayoutParams {
	return fundraiser.PayoutParams{FundraiserID: flow.trip.ID, TreasurerID: flow.treasurer.ID, Amount: amount, Title: "Tickets"}
}

func (flow *moneyFlow) payOut(t *testing.T, amount int64) {
	t.Helper()
	if _, err := flow.repo.CreatePayout(t.Context(), flow.payoutParams(amount)); err != nil {
		t.Fatalf("CreatePayout: %v", err)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) returnMoney(t *testing.T, amount int64) {
	t.Helper()
	if _, err := flow.repo.CreateReturn(t.Context(), flow.payoutParams(amount)); err != nil {
		t.Fatalf("CreateReturn: %v", err)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) lowerAmountPerChild(t *testing.T, amount int64) {
	t.Helper()
	if _, err := flow.repo.Update(t.Context(), flow.trip.ID, newFundraiser(flow.trip.ClassID, amount)); err != nil {
		t.Fatalf("Update: %v", err)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) removeChild(t *testing.T, childID int64) {
	t.Helper()
	if err := class.NewClassRepository(flow.db).RemoveChild(t.Context(), flow.trip.ClassID, childID); err != nil {
		t.Fatalf("RemoveChild: %v", err)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) closeTrip(t *testing.T) {
	t.Helper()
	before := flow.shownTrip(t)
	if _, err := flow.repo.Close(t.Context(), flow.trip.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	after := flow.shownTrip(t)
	if after.CollectedAmount != before.CollectedAmount || after.PaidOutAmount != before.PaidOutAmount {
		t.Fatalf("closing changed the totals to %d collected and %d paid out, want %d and %d", after.CollectedAmount, after.PaidOutAmount, before.CollectedAmount, before.PaidOutAmount)
	}
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) shownTrip(t *testing.T) *fundraisermodel.Fundraiser {
	t.Helper()
	trip, err := flow.repo.GetForUser(t.Context(), flow.trip.ID, flow.treasurer.ID)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	return trip
}

func (flow *moneyFlow) assertWallet(t *testing.T, owner *model.User, want int64) {
	t.Helper()
	assertBalance(t, flow.db, *owner.WalletAccountID, want)
}

func (flow *moneyFlow) assertFundraiserAccount(t *testing.T, want int64) {
	t.Helper()
	assertBalance(t, flow.db, flow.trip.AccountID, want)
}

func (flow *moneyFlow) assertMoneyKept(t *testing.T) {
	t.Helper()
	var accounts []struct {
		ID      int64
		Balance int64
		Moved   int64
	}
	err := flow.db.Raw(`SELECT id, balance,
		coalesce((SELECT sum(amount) FROM transfers WHERE to_account_id = accounts.id), 0)
		- coalesce((SELECT sum(amount) FROM transfers WHERE from_account_id = accounts.id), 0) AS moved
		FROM accounts ORDER BY id`).
		Scan(&accounts).
		Error
	if err != nil {
		t.Fatalf("sum transfers of accounts: %v", err)
	}
	var total int64
	for _, account := range accounts {
		if account.Balance != account.Moved {
			t.Fatalf("Account %d holds %d, but its transfers add up to %d", account.ID, account.Balance, account.Moved)
		}
		total += account.Balance
	}
	if want := flow.toppedUp - flow.sentOut; total != want {
		t.Fatalf("all accounts hold %d, want the %d topped up minus the %d sent out", total, flow.toppedUp, flow.sentOut)
	}

	trip := flow.shownTrip(t)
	shown := trip.CollectedAmount - trip.PaidOutAmount
	if trip.ClosedAt != nil {
		shown = 0
	}
	if trip.Account.Balance != shown {
		t.Fatalf("fundraiser shows %d collected and %d paid out, but its account holds %d", trip.CollectedAmount, trip.PaidOutAmount, trip.Account.Balance)
	}
	if trip.PaidOutAmount < 0 {
		t.Fatalf("fundraiser shows %d paid out, more came back than was paid out", trip.PaidOutAmount)
	}
	flow.assertRefundsGoBackToWhoPaid(t)
}

func (flow *moneyFlow) assertRefundsGoBackToWhoPaid(t *testing.T) {
	t.Helper()
	var unmatched []int64
	err := flow.db.Raw(`SELECT p.id FROM fundraiser_payments p
		JOIN transfers t ON t.id = p.transfer_id
		JOIN fundraisers f ON f.id = p.fundraiser_id
		WHERE abs(p.amount) <> t.amount
			OR p.amount > 0 AND t.to_account_id IS DISTINCT FROM f.account_id
			OR p.amount < 0 AND t.from_account_id IS DISTINCT FROM f.account_id
		ORDER BY p.id`).
		Scan(&unmatched).
		Error
	if err != nil {
		t.Fatalf("match payments with their transfers: %v", err)
	}
	if len(unmatched) > 0 {
		t.Fatalf("payments %v do not match their transfers", unmatched)
	}

	var gotBackMore []struct {
		ChildID  int64
		WalletID int64
		Paid     int64
	}
	err = flow.db.Raw(`SELECT p.child_id,
			CASE WHEN p.amount > 0 THEN t.from_account_id ELSE t.to_account_id END AS wallet_id,
			sum(p.amount) AS paid
		FROM fundraiser_payments p
		JOIN transfers t ON t.id = p.transfer_id
		GROUP BY p.fundraiser_id, 1, 2
		HAVING sum(p.amount) < 0`).
		Scan(&gotBackMore).
		Error
	if err != nil {
		t.Fatalf("sum payments of every payer: %v", err)
	}
	if len(gotBackMore) > 0 {
		t.Fatalf("payers got back more than they paid for a child: %+v", gotBackMore)
	}
}

type moneySnapshot struct {
	balances  map[int64]int64
	transfers int64
	payments  int64
	payouts   int64
}

func (flow *moneyFlow) snapshot(t *testing.T) moneySnapshot {
	t.Helper()
	var accounts []model.Account
	if err := flow.db.Order("id").Find(&accounts).Error; err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	balances := make(map[int64]int64, len(accounts))
	for _, account := range accounts {
		balances[account.ID] = account.Balance
	}
	return moneySnapshot{
		balances:  balances,
		transfers: count(t, flow.db, "transfers"),
		payments:  count(t, flow.db, "fundraiser_payments"),
		payouts:   count(t, flow.db, "fundraiser_payouts"),
	}
}

func (flow *moneyFlow) assertMovesNothing(t *testing.T, operation string, want error, run func() error) {
	t.Helper()
	before := flow.snapshot(t)
	if err := run(); !errors.Is(err, want) {
		t.Fatalf("%s = %v, want %v", operation, err, want)
	}
	flow.assertNothingMovedSince(t, operation, before)
	flow.assertMoneyKept(t)
}

func (flow *moneyFlow) assertNothingMovedSince(t *testing.T, operation string, before moneySnapshot) {
	t.Helper()
	after := flow.snapshot(t)
	if !maps.Equal(after.balances, before.balances) || after.transfers != before.transfers || after.payments != before.payments || after.payouts != before.payouts {
		t.Fatalf("%s changed the money: %+v, want %+v", operation, after, before)
	}
}

type moneyOperation struct {
	name string
	run  func() error
}

func (flow *moneyFlow) fundraiserOperations(t *testing.T, childID int64, payer *model.User) []moneyOperation {
	ctx := t.Context()
	return []moneyOperation{
		{"Pay", func() error {
			_, err := flow.repo.Pay(ctx, payParams(flow.trip, childID, payer.ID, 1000))
			return err
		}},
		{"Withdraw", func() error {
			_, err := flow.repo.Withdraw(ctx, flow.withdrawParams(childID, payer))
			return err
		}},
		{"CreatePayout", func() error {
			_, err := flow.repo.CreatePayout(ctx, flow.payoutParams(1000))
			return err
		}},
		{"CreateReturn", func() error {
			_, err := flow.repo.CreateReturn(ctx, flow.payoutParams(1000))
			return err
		}},
		{"Close", func() error {
			_, err := flow.repo.Close(ctx, flow.trip.ID)
			return err
		}},
	}
}

var refusals = []error{
	fundraiser.ErrClosed,
	fundraiser.ErrAlreadyPaid,
	fundraiser.ErrOverpayment,
	fundraiser.ErrNothingToWithdraw,
	fundraiser.ErrMoneyPaidOut,
	fundraiser.ErrReturnExceedsPaidOut,
	fundraiser.ErrChildNotInClass,
	ledger.ErrInsufficientFunds,
}

func succeededOrRefused(t *testing.T, operation string, err error) bool {
	if err == nil {
		return true
	}
	for _, refusal := range refusals {
		if errors.Is(err, refusal) {
			return false
		}
	}
	t.Errorf("%s = %v, want it to succeed or be refused", operation, err)
	return false
}

func TestMoneyFlowFromTopUpToExternalTransferKeepsEveryGrosz(t *testing.T) {
	flow := setUpMoneyFlow(t, 4500)
	annParent, benParent := flow.newUser(t), flow.newUser(t)
	ann, ben := flow.addChild(t, annParent, "Ann"), flow.addChild(t, benParent, "Ben")

	flow.topUp(t, annParent, 10000)
	flow.topUp(t, benParent, 5000)
	flow.pay(t, ann, annParent, 4500)
	flow.pay(t, ben, benParent, 2000)
	flow.withdraw(t, ben, benParent)
	flow.assertWallet(t, benParent, 5000)
	flow.pay(t, ben, benParent, 3000)
	flow.assertFundraiserAccount(t, 7500)

	flow.payOut(t, 6000)
	flow.returnMoney(t, 1000)
	flow.assertWallet(t, flow.treasurer, 5000)
	flow.assertFundraiserAccount(t, 2500)

	flow.closeTrip(t)
	flow.assertFundraiserAccount(t, 0)
	flow.assertWallet(t, annParent, 10000-4500+1500)
	flow.assertWallet(t, benParent, 5000-3000+1000)

	flow.addExternalAccount(t, annParent)
	flow.addExternalAccount(t, flow.treasurer)
	flow.sendOut(t, annParent, 7000)
	flow.sendOut(t, flow.treasurer, 5000)
	flow.assertWallet(t, annParent, 0)
	flow.assertWallet(t, flow.treasurer, 0)
	flow.assertWallet(t, benParent, 3000)
}

func TestClosingRefundsSplitTheRestWithoutLosingAGrosz(t *testing.T) {
	flow := setUpMoneyFlow(t, 300)
	parent := flow.newUser(t)
	ann := flow.addChild(t, parent, "Ann")
	payers := []*model.User{parent, flow.newUser(t), flow.newUser(t)}
	for _, payer := range payers {
		flow.topUp(t, payer, 1000)
		flow.pay(t, ann, payer, 100)
	}

	flow.payOut(t, 100)
	flow.closeTrip(t)

	flow.assertFundraiserAccount(t, 0)
	flow.assertWallet(t, flow.treasurer, 100)
	flow.assertWallet(t, payers[0], 1000-100+67)
	flow.assertWallet(t, payers[1], 1000-100+67)
	flow.assertWallet(t, payers[2], 1000-100+66)
}

func TestChildrenWhoLeaveGetTheirMoneyBackOnce(t *testing.T) {
	flow := setUpMoneyFlow(t, 3000)
	annParent, benParent, cidParent := flow.newUser(t), flow.newUser(t), flow.newUser(t)
	ann := flow.addChild(t, annParent, "Ann")
	ben := flow.addChild(t, benParent, "Ben")
	cid := flow.addChild(t, cidParent, "Cid")
	for _, paid := range []struct {
		child  int64
		parent *model.User
	}{{ann, annParent}, {ben, benParent}, {cid, cidParent}} {
		flow.topUp(t, paid.parent, 3000)
		flow.pay(t, paid.child, paid.parent, 3000)
	}

	flow.removeChild(t, ann)
	flow.assertWallet(t, annParent, 3000)
	flow.assertFundraiserAccount(t, 6000)

	flow.payOut(t, 2000)
	flow.removeChild(t, ben)
	flow.assertWallet(t, benParent, 0)
	flow.assertFundraiserAccount(t, 4000)

	flow.closeTrip(t)
	flow.assertFundraiserAccount(t, 0)
	flow.assertWallet(t, annParent, 3000)
	flow.assertWallet(t, benParent, 2000)
	flow.assertWallet(t, cidParent, 2000)
	flow.assertWallet(t, flow.treasurer, 2000)
}

func TestLoweringTheAmountPerChildGivesTheRestBackOnClosing(t *testing.T) {
	flow := setUpMoneyFlow(t, 5000)
	annParent, benParent := flow.newUser(t), flow.newUser(t)
	ann, ben := flow.addChild(t, annParent, "Ann"), flow.addChild(t, benParent, "Ben")
	flow.topUp(t, annParent, 5000)
	flow.topUp(t, benParent, 5000)
	flow.pay(t, ann, annParent, 5000)
	flow.pay(t, ben, benParent, 2000)

	flow.lowerAmountPerChild(t, 3000)
	flow.assertFundraiserAccount(t, 7000)
	flow.pay(t, ben, benParent, 1000)
	flow.payOut(t, 6000)
	flow.closeTrip(t)

	flow.assertFundraiserAccount(t, 0)
	flow.assertWallet(t, flow.treasurer, 6000)
	flow.assertWallet(t, annParent, 5000-5000+1250)
	flow.assertWallet(t, benParent, 5000-3000+750)
}

func TestFailedMoneyOperationsMoveNothing(t *testing.T) {
	flow := setUpMoneyFlow(t, 4500)
	parent := flow.newUser(t)
	ann := flow.addChild(t, parent, "Ann")
	ctx := t.Context()
	flow.topUp(t, parent, 3000)

	flow.assertMovesNothing(t, "Pay more than the child owes", fundraiser.ErrOverpayment, func() error {
		_, err := flow.repo.Pay(ctx, payParams(flow.trip, ann, parent.ID, 5000))
		return err
	})
	flow.assertMovesNothing(t, "Pay more than the wallet holds", ledger.ErrInsufficientFunds, func() error {
		_, err := flow.repo.Pay(ctx, payParams(flow.trip, ann, parent.ID, 4000))
		return err
	})
	flow.pay(t, ann, parent, 3000)
	flow.assertMovesNothing(t, "CreatePayout above the balance", ledger.ErrInsufficientFunds, func() error {
		_, err := flow.repo.CreatePayout(ctx, flow.payoutParams(4000))
		return err
	})
	flow.payOut(t, 1000)
	flow.assertMovesNothing(t, "CreateReturn above what was paid out", fundraiser.ErrReturnExceedsPaidOut, func() error {
		_, err := flow.repo.CreateReturn(ctx, flow.payoutParams(2000))
		return err
	})
	flow.assertMovesNothing(t, "Withdraw while money is paid out", fundraiser.ErrMoneyPaidOut, func() error {
		_, err := flow.repo.Withdraw(ctx, flow.withdrawParams(ann, parent))
		return err
	})
	flow.assertMovesNothing(t, "TransferToExternalAccount without an external account", wallet.ErrNoExternalAccount, func() error {
		_, err := flow.wallets.TransferToExternalAccount(ctx, parent.ID, 1, "Rent")
		return err
	})
	flow.addExternalAccount(t, parent)
	flow.assertMovesNothing(t, "TransferToExternalAccount above the balance", ledger.ErrInsufficientFunds, func() error {
		_, err := flow.wallets.TransferToExternalAccount(ctx, parent.ID, 1, "Rent")
		return err
	})
	flow.addExternalAccount(t, flow.treasurer)
	flow.sendOut(t, flow.treasurer, 1000)
	flow.assertMovesNothing(t, "CreateReturn above the treasurer's wallet", ledger.ErrInsufficientFunds, func() error {
		_, err := flow.repo.CreateReturn(ctx, flow.payoutParams(1000))
		return err
	})
}

func TestZeroAndNegativeAmountsMoveNothing(t *testing.T) {
	flow := setUpMoneyFlow(t, 4500)
	parent := flow.newUser(t)
	ann := flow.addChild(t, parent, "Ann")
	ctx := t.Context()
	flow.addExternalAccount(t, parent)
	flow.topUp(t, parent, 5000)
	flow.pay(t, ann, parent, 2000)
	flow.payOut(t, 1000)

	for _, amount := range []int64{0, -500} {
		operations := []moneyOperation{
			{"Deposit", func() error {
				_, err := flow.wallets.Deposit(ctx, parent.ID, amount, "Wallet top-up", "BLIK")
				return err
			}},
			{"TransferToExternalAccount", func() error {
				_, err := flow.wallets.TransferToExternalAccount(ctx, parent.ID, amount, "Rent")
				return err
			}},
			{"Pay", func() error {
				_, err := flow.repo.Pay(ctx, payParams(flow.trip, ann, parent.ID, amount))
				return err
			}},
			{"CreatePayout", func() error {
				_, err := flow.repo.CreatePayout(ctx, flow.payoutParams(amount))
				return err
			}},
			{"CreateReturn", func() error {
				_, err := flow.repo.CreateReturn(ctx, flow.payoutParams(amount))
				return err
			}},
		}
		for _, operation := range operations {
			flow.assertMovesNothing(t, fmt.Sprintf("%s of %d", operation.name, amount), ledger.ErrInvalidAmount, operation.run)
		}
	}
}

func TestConcurrentMoneyOperationsKeepTheMoney(t *testing.T) {
	for _, closeAfter := range []int64{0, 5, 10, 15, 20, math.MaxInt64} {
		name := fmt.Sprintf("closing after %d operations", closeAfter)
		if closeAfter == math.MaxInt64 {
			name = "closing after all operations"
		}
		t.Run(name, func(t *testing.T) {
			flow := setUpMoneyFlow(t, 3000)
			parents := make([]*model.User, 4)
			children := make([]int64, len(parents))
			for i := range parents {
				parents[i] = flow.newUser(t)
				children[i] = flow.addChild(t, parents[i], fmt.Sprintf("Kid%d", i))
				flow.addExternalAccount(t, parents[i])
				flow.topUp(t, parents[i], 4000)
			}
			ctx := t.Context()
			var sentOut, finished atomic.Int64
			mayClose := make(chan struct{})
			if closeAfter == 0 {
				close(mayClose)
			}
			countFinished := func() {
				if finished.Add(1) == closeAfter {
					close(mayClose)
				}
			}
			finish := func(operation string, err error) bool {
				countFinished()
				return succeededOrRefused(t, operation, err)
			}
			var workers sync.WaitGroup

			for i, parent := range parents {
				workers.Go(func() {
					pay := func(childID, amount int64) {
						_, err := flow.repo.Pay(ctx, payParams(flow.trip, childID, parent.ID, amount))
						finish("Pay", err)
					}
					pay(children[i], 1000)
					pay(children[(i+1)%len(children)], 500)
					_, err := flow.repo.Withdraw(ctx, flow.withdrawParams(children[i], parent))
					finish("Withdraw", err)
					pay(children[i], 3000)
				})
				workers.Go(func() {
					for range 2 {
						_, err := flow.wallets.TransferToExternalAccount(ctx, parent.ID, 1500, "Rent")
						if finish("TransferToExternalAccount", err) {
							sentOut.Add(1500)
						}
					}
				})
			}
			workers.Go(func() {
				for _, amount := range []int64{1000, -500, 2000, -1500} {
					var err error
					if amount > 0 {
						_, err = flow.repo.CreatePayout(ctx, flow.payoutParams(amount))
					} else {
						_, err = flow.repo.CreateReturn(ctx, flow.payoutParams(-amount))
					}
					finish("CreatePayout or CreateReturn", err)
				}
			})
			workers.Go(func() {
				for _, childID := range children[:2] {
					if err := class.NewClassRepository(flow.db).RemoveChild(ctx, flow.trip.ClassID, childID); err != nil {
						t.Errorf("RemoveChild: %v", err)
					}
					countFinished()
				}
			})
			othersDone := make(chan struct{})
			go func() {
				workers.Wait()
				close(othersDone)
			}()
			select {
			case <-mayClose:
			case <-othersDone:
			}
			_, closeErr := flow.repo.Close(ctx, flow.trip.ID)
			<-othersDone
			if closeErr != nil {
				t.Fatalf("Close: %v", closeErr)
			}

			flow.sentOut = sentOut.Load()
			flow.assertMoneyKept(t)
			trip := flow.shownTrip(t)
			if trip.ClosedAt == nil {
				t.Fatalf("fundraiser is still open after closing")
			}
			flow.assertWallet(t, flow.treasurer, trip.PaidOutAmount)
		})
	}
}

func TestConcurrentRefundsToTheSameParentsAllGoThrough(t *testing.T) {
	for _, test := range []struct {
		name   string
		refund func(t *testing.T, flow *moneyFlow, other *fundraisermodel.Fundraiser, leaverID int64) error
	}{
		{"closing two fundraisers", func(t *testing.T, flow *moneyFlow, other *fundraisermodel.Fundraiser, _ int64) error {
			_, err := flow.repo.Close(t.Context(), other.ID)
			return err
		}},
		{"closing while a child leaves another class", func(t *testing.T, flow *moneyFlow, other *fundraisermodel.Fundraiser, leaverID int64) error {
			return class.NewClassRepository(flow.db).RemoveChild(t.Context(), other.ClassID, leaverID)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for range 10 {
				flow := setUpMoneyFlow(t, 3000)
				first, second := flow.newUser(t), flow.newUser(t)
				flow.topUp(t, first, 10000)
				flow.topUp(t, second, 10000)
				payInto := func(f *fundraisermodel.Fundraiser, childID int64, payers ...*model.User) {
					for _, payer := range payers {
						if _, err := flow.repo.Pay(t.Context(), payParams(f, childID, payer.ID, 500)); err != nil {
							t.Fatalf("Pay: %v", err)
						}
					}
				}
				payInto(flow.trip, flow.addChild(t, first, "Ann"), first, second)
				other, err := flow.repo.Create(t.Context(), newFundraiser(createClass(t, flow.db, flow.treasurer.ID), 3000))
				if err != nil {
					t.Fatalf("create fundraiser: %v", err)
				}
				leaverID := createChild(t, flow.db, first.ID, "Ben")
				joinClass(t, flow.db, leaverID, other.ClassID, first.ID, &startDate)
				payInto(other, leaverID, second, first)

				var closeErr, refundErr error
				var refunds sync.WaitGroup
				refunds.Go(func() { _, closeErr = flow.repo.Close(t.Context(), flow.trip.ID) })
				refunds.Go(func() { refundErr = test.refund(t, flow, other, leaverID) })
				refunds.Wait()
				if closeErr != nil || refundErr != nil {
					t.Fatalf("Close = %v, the other refund = %v, want both to go through", closeErr, refundErr)
				}
				flow.assertMoneyKept(t)
				flow.assertWallet(t, first, 10000)
				flow.assertWallet(t, second, 10000)
			}
		})
	}
}

func TestRandomMoneyOperationsKeepTheMoney(t *testing.T) {
	for seed := range uint64(5) {
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 26))
			flow := setUpMoneyFlow(t, 3000)
			flow.addExternalAccount(t, flow.treasurer)
			people := []*model.User{flow.treasurer}
			parentOf := make(map[int64]*model.User)
			var children []int64
			for i, kids := range [][]string{{"Ann", "Ben"}, {"Cid"}, {"Dot"}} {
				parent := flow.newUser(t)
				flow.addExternalAccount(t, parent)
				flow.topUp(t, parent, 6000+int64(i)*1000)
				people = append(people, parent)
				for _, name := range kids {
					childID := flow.addChild(t, parent, name)
					parentOf[childID] = parent
					children = append(children, childID)
				}
			}
			inClass := make(map[int64]bool)
			for _, childID := range children {
				inClass[childID] = true
			}
			ctx := t.Context()
			classes := class.NewClassRepository(flow.db)

			operations := []string{
				"Deposit", "TransferToExternalAccount",
				"Pay", "Pay", "Pay", "Pay", "Withdraw", "Withdraw",
				"CreatePayout", "CreateReturn", "CreateReturn", "Update",
				"RemoveChild", "JoinClass", "JoinClass",
			}
			var last string
			defer func() {
				if t.Failed() {
					t.Logf("failed after %s", last)
				}
			}()
			for step := range 150 {
				operation := operations[random.IntN(len(operations))]
				person := people[random.IntN(len(people))]
				childID := children[random.IntN(len(children))]
				amount := 1 + random.Int64N(3000)
				if operation == "RemoveChild" || operation == "JoinClass" {
					var candidates []int64
					for _, id := range children {
						if inClass[id] == (operation == "RemoveChild") {
							candidates = append(candidates, id)
						}
					}
					if len(candidates) == 0 {
						continue
					}
					childID = candidates[random.IntN(len(candidates))]
				}
				before := flow.snapshot(t)
				var err error
				switch operation {
				case "Deposit":
					if _, err := flow.wallets.Deposit(ctx, person.ID, amount, "Wallet top-up", "BLIK"); err != nil {
						t.Fatalf("step %d: Deposit: %v", step, err)
					}
					flow.toppedUp += amount
				case "TransferToExternalAccount":
					if _, err = flow.wallets.TransferToExternalAccount(ctx, person.ID, amount, "Rent"); err == nil {
						flow.sentOut += amount
					}
				case "Pay":
					_, err = flow.repo.Pay(ctx, payParams(flow.trip, childID, person.ID, amount))
				case "Withdraw":
					_, err = flow.repo.Withdraw(ctx, flow.withdrawParams(childID, person))
				case "CreatePayout":
					_, err = flow.repo.CreatePayout(ctx, flow.payoutParams(amount))
				case "CreateReturn":
					if paidOut := flow.shownTrip(t).PaidOutAmount; paidOut > 0 && random.IntN(2) == 0 {
						amount = paidOut
					}
					_, err = flow.repo.CreateReturn(ctx, flow.payoutParams(amount))
				case "Update":
					amount = 1000 + random.Int64N(4000)
					if _, err := flow.repo.Update(ctx, flow.trip.ID, newFundraiser(flow.trip.ClassID, amount)); err != nil {
						t.Fatalf("step %d: Update: %v", step, err)
					}
				case "RemoveChild":
					if err := classes.RemoveChild(ctx, flow.trip.ClassID, childID); err != nil {
						t.Fatalf("step %d: RemoveChild: %v", step, err)
					}
					inClass[childID] = false
				case "JoinClass":
					joinClass(t, flow.db, childID, flow.trip.ClassID, parentOf[childID].ID, &startDate)
					inClass[childID] = true
				}

				operation = fmt.Sprintf("step %d: %s (user %d, child %d, amount %d)", step, operation, person.ID, childID, amount)
				last = operation
				succeeded := succeededOrRefused(t, operation, err)
				if t.Failed() {
					t.FailNow()
				}
				if !succeeded {
					flow.assertNothingMovedSince(t, operation, before)
				}
				flow.assertMoneyKept(t)
			}

			flow.closeTrip(t)
			flow.assertFundraiserAccount(t, 0)
		})
	}
}

func TestBlockedAndClosedFundraisersMoveNoMoney(t *testing.T) {
	flow := setUpMoneyFlow(t, 4500)
	parent, moderator := flow.newUser(t), flow.newUser(t)
	ann := flow.addChild(t, parent, "Ann")
	flow.topUp(t, parent, 10000)
	flow.pay(t, ann, parent, 2000)
	admins := admin.NewAdminRepository(flow.db)

	if err := admins.BlockFundraiser(t.Context(), flow.trip.ID, moderator.ID, "Unclear goal"); err != nil {
		t.Fatalf("BlockFundraiser: %v", err)
	}
	for _, operation := range flow.fundraiserOperations(t, ann, parent) {
		flow.assertMovesNothing(t, operation.name+" while blocked", fundraiser.ErrBlocked, operation.run)
	}
	if err := admins.UnblockFundraiser(t.Context(), flow.trip.ID, moderator.ID, "Goal explained"); err != nil {
		t.Fatalf("UnblockFundraiser: %v", err)
	}

	flow.closeTrip(t)
	flow.assertWallet(t, parent, 10000)
	for _, operation := range flow.fundraiserOperations(t, ann, parent) {
		flow.assertMovesNothing(t, operation.name+" after closing", fundraiser.ErrClosed, operation.run)
	}
	flow.assertMovesNothing(t, "RemoveChild after closing", nil, func() error {
		return class.NewClassRepository(flow.db).RemoveChild(t.Context(), flow.trip.ClassID, ann)
	})
}
