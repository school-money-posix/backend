package fundraiser_test

import (
	"fmt"
	"testing"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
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
	if _, err := flow.repo.Close(t.Context(), flow.trip.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	flow.assertMoneyKept(t)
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
