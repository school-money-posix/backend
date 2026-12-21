package fundraiser_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

var (
	startDate = time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	endDate   = time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestCreateOpensAnAccount(t *testing.T) {
	db := dbtest.DB(t)
	classID := createClass(t, db, createUser(t, db))

	created, err := fundraiser.NewFundraiserRepository(db).Create(t.Context(), newFundraiser(classID, 4500))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == 0 || created.Goal != "Theatre trip" || created.Description != "Tickets and the bus" || created.AmountPerChild != 4500 {
		t.Fatalf("Create = %+v, want a saved Fundraiser with the given details", created)
	}
	if !created.StartDate.Equal(startDate) || !created.EndDate.Equal(endDate) {
		t.Fatalf("Create dates = %v - %v, want %v - %v", created.StartDate, created.EndDate, startDate, endDate)
	}
	if created.Class.ID != classID || created.Class.Name != "3B" {
		t.Fatalf("Create Class = %+v, want Class %d loaded", created.Class, classID)
	}
	if created.AccountID == 0 || created.Account.ID != created.AccountID || len(created.Account.IBAN) != 28 || created.Account.Balance != 0 {
		t.Fatalf("Create Account = %d %+v, want a new empty Account loaded", created.AccountID, created.Account)
	}
	if created.ChildrenCount != 0 || created.CollectedAmount != 0 || created.LogoID != nil {
		t.Fatalf("Create totals = %d children, %d collected, logo %v, want none", created.ChildrenCount, created.CollectedAmount, created.LogoID)
	}
}

func TestEveryFundraiserHasItsOwnAccount(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	classID := createClass(t, db, createUser(t, db))

	first := createFundraiser(t, repo, classID)
	second := createFundraiser(t, repo, classID)
	if first.AccountID == second.AccountID || first.Account.IBAN == second.Account.IBAN {
		t.Fatalf("Accounts = %+v and %+v, want two different Accounts", first.Account, second.Account)
	}
}

func TestCreateWithUnknownClassLeavesNoAccount(t *testing.T) {
	db := dbtest.DB(t)

	_, err := fundraiser.NewFundraiserRepository(db).Create(t.Context(), newFundraiser(999, 4500))
	if !errors.Is(err, gorm.ErrForeignKeyViolated) {
		t.Fatalf("Create error = %v, want %v", err, gorm.ErrForeignKeyViolated)
	}
	if n := count(t, db, "accounts"); n != 0 {
		t.Fatalf("accounts after failed Create = %d, want 0", n)
	}
}

func TestCreateRejectsEndBeforeStart(t *testing.T) {
	db := dbtest.DB(t)
	f := newFundraiser(createClass(t, db, createUser(t, db)), 4500)
	f.StartDate, f.EndDate = endDate, startDate

	_, err := fundraiser.NewFundraiserRepository(db).Create(t.Context(), f)
	if !errors.Is(err, gorm.ErrCheckConstraintViolated) {
		t.Fatalf("Create error = %v, want %v", err, gorm.ErrCheckConstraintViolated)
	}
	if n := count(t, db, "fundraisers"); n != 0 {
		t.Fatalf("fundraisers after failed Create = %d, want 0", n)
	}
}

func TestUserSeesFundraisersOfTheirClasses(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	alice, bob, parent := createUser(t, db), createUser(t, db), createUser(t, db)
	aliceClass, bobClass := createClass(t, db, alice), createClass(t, db, bob)
	joinClass(t, db, createChild(t, db, parent, "Ann"), aliceClass, parent, nil)
	joinClass(t, db, createChild(t, db, parent, "Ben"), bobClass, parent, &startDate)
	first := createFundraiser(t, repo, aliceClass)
	other := createFundraiser(t, repo, bobClass)
	second := createFundraiser(t, repo, aliceClass)

	list, err := repo.ListForUser(t.Context(), alice)
	if err != nil {
		t.Fatalf("ListForUser: %v", err)
	}
	if len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Fatalf("ListForUser of the treasurer = %+v, want Fundraisers %d and %d", list, second.ID, first.ID)
	}

	list, err = repo.ListForUser(t.Context(), parent)
	if err != nil {
		t.Fatalf("ListForUser: %v", err)
	}
	if len(list) != 1 || list[0].ID != other.ID || list[0].ChildrenCount != 1 || list[0].Account.ID != other.AccountID {
		t.Fatalf("ListForUser of the parent = %+v, want Fundraiser %d of the Class with an approved Child", list, other.ID)
	}

	got, err := repo.GetForUser(t.Context(), other.ID, parent)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if got.ID != other.ID || got.Class.TreasurerID != bob {
		t.Fatalf("GetForUser = %+v, want Fundraiser %d of the Class of User %d", got, other.ID, bob)
	}

	for user, id := range map[int64]int64{parent: first.ID, bob: first.ID, alice: other.ID, createUser(t, db): second.ID} {
		if _, err := repo.GetForUser(t.Context(), id, user); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("GetForUser(%d) by User %d error = %v, want %v", id, user, err, gorm.ErrRecordNotFound)
		}
	}
}

func TestUpdateChangesDetails(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	changed := model.Fundraiser{Goal: "Cinema", Description: "Popcorn included", StartDate: endDate, EndDate: endDate.AddDate(0, 1, 0), AmountPerChild: 3000}

	updated, err := repo.Update(t.Context(), f.ID, changed)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Goal != "Cinema" || updated.Description != "Popcorn included" || updated.AmountPerChild != 3000 {
		t.Fatalf("Update = %+v, want the new details", updated)
	}
	if !updated.StartDate.Equal(changed.StartDate) || !updated.EndDate.Equal(changed.EndDate) {
		t.Fatalf("Update dates = %v - %v, want %v - %v", updated.StartDate, updated.EndDate, changed.StartDate, changed.EndDate)
	}
	if updated.AccountID != f.AccountID || updated.ClassID != f.ClassID || updated.Class.ID != f.ClassID {
		t.Fatalf("Update = %+v, want the same Class and Account", updated)
	}
}

func TestLoweringAmountPerChildRefundsTheExcessToEveryPayer(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	alice, bob := createPayer(t, db, 10000), createPayer(t, db, 10000)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	ann, ben := createChild(t, db, alice.ID, "Ann"), createChild(t, db, bob.ID, "Ben")
	joinClass(t, db, ann, f.ClassID, alice.ID, &startDate)
	joinClass(t, db, ben, f.ClassID, bob.ID, &startDate)
	for _, p := range []fundraiser.PayParams{payParams(f, ann, alice.ID, 2000), payParams(f, ann, bob.ID, 2500), payParams(f, ben, bob.ID, 1000)} {
		if _, err := repo.Pay(t.Context(), p); err != nil {
			t.Fatalf("Pay: %v", err)
		}
	}

	updated, err := repo.Update(t.Context(), f.ID, newFundraiser(f.ClassID, 3000))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.AmountPerChild != 3000 || updated.CollectedAmount != 4000 {
		t.Fatalf("Update = %d per child, %d collected, want 3000 and 4000", updated.AmountPerChild, updated.CollectedAmount)
	}

	payments, err := repo.ListPayments(t.Context(), f.ID)
	if err != nil {
		t.Fatalf("ListPayments: %v", err)
	}
	if len(payments) != 5 || payments[0].ChildID != ann || payments[1].ChildID != ann {
		t.Fatalf("ListPayments = %+v, want 3 payments and 2 refunds for Child %d", payments, ann)
	}
	toBob, toAlice := payments[0], payments[1]
	if toAlice.PaidBy.ID != alice.ID || toAlice.Amount != -667 || toBob.PaidBy.ID != bob.ID || toBob.Amount != -833 {
		t.Fatalf("refunds = %+v, want -667 to User %d and -833 to User %d", payments[:2], alice.ID, bob.ID)
	}
	assertTransfer(t, db, toAlice.TransferID, f.AccountID, *alice.WalletAccountID, 667, "Refund for Ann Smith")
	assertTransfer(t, db, toBob.TransferID, f.AccountID, *bob.WalletAccountID, 833, "Refund for Ann Smith")
	assertBalance(t, db, *alice.WalletAccountID, 8667)
	assertBalance(t, db, *bob.WalletAccountID, 7333)
	assertBalance(t, db, f.AccountID, 4000)

	children, err := repo.ListChildren(t.Context(), f.ID)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 2 || children[0].ID != ann || children[0].PaidAmount != 3000 || children[1].ID != ben || children[1].PaidAmount != 1000 {
		t.Fatalf("ListChildren = %+v, want Ann with 3000 and Ben with 1000 paid", children)
	}
	if _, err := repo.Pay(t.Context(), payParams(f, ann, alice.ID, 100)); !errors.Is(err, fundraiser.ErrAlreadyPaid) {
		t.Fatalf("Pay after the refund error = %v, want %v", err, fundraiser.ErrAlreadyPaid)
	}
}

func TestRaisingAmountPerChildLetsPayTheDifference(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createPayer(t, db, 10000)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	ann := createChild(t, db, parent.ID, "Ann")
	joinClass(t, db, ann, f.ClassID, parent.ID, &startDate)
	if _, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 4500)); err != nil {
		t.Fatalf("Pay: %v", err)
	}

	updated, err := repo.Update(t.Context(), f.ID, newFundraiser(f.ClassID, 6000))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.AmountPerChild != 6000 || updated.CollectedAmount != 4500 || count(t, db, "fundraiser_payments") != 1 {
		t.Fatalf("Update = %d per child, %d collected, want 6000 and 4500 without refunds", updated.AmountPerChild, updated.CollectedAmount)
	}

	payment, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 2000))
	if err != nil {
		t.Fatalf("Pay: %v", err)
	}
	if payment.Amount != 1500 || payment.Change != 500 || payment.PaidAmount != 6000 {
		t.Fatalf("Pay = %+v, want the 1500 difference and 500 change", payment)
	}
	assertBalance(t, db, *parent.WalletAccountID, 4000)
}

func TestRemovingChildFromClassRefundsEverythingPaidForIt(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	alice, bob := createPayer(t, db, 10000), createPayer(t, db, 10000)
	classID := createClass(t, db, createUser(t, db))
	f, other := createFundraiser(t, repo, classID), createFundraiser(t, repo, classID)
	ann, ben := createChild(t, db, alice.ID, "Ann"), createChild(t, db, bob.ID, "Ben")
	joinClass(t, db, ann, classID, alice.ID, &startDate)
	joinClass(t, db, ben, classID, bob.ID, &startDate)
	for _, p := range []fundraiser.PayParams{payParams(f, ann, alice.ID, 2000), payParams(f, ann, bob.ID, 1000), payParams(f, ben, bob.ID, 4500), payParams(other, ann, alice.ID, 4500)} {
		if _, err := repo.Pay(t.Context(), p); err != nil {
			t.Fatalf("Pay: %v", err)
		}
	}

	if err := class.NewClassRepository(db).RemoveChild(t.Context(), classID, ann); err != nil {
		t.Fatalf("RemoveChild: %v", err)
	}

	assertBalance(t, db, *alice.WalletAccountID, 10000)
	assertBalance(t, db, *bob.WalletAccountID, 5500)
	assertBalance(t, db, f.AccountID, 4500)
	assertBalance(t, db, other.AccountID, 0)

	payments, err := repo.ListPayments(t.Context(), f.ID)
	if err != nil {
		t.Fatalf("ListPayments: %v", err)
	}
	if len(payments) != 5 || payments[0].ChildID != ann || payments[1].ChildID != ann {
		t.Fatalf("ListPayments = %+v, want 3 payments and 2 refunds for Child %d", payments, ann)
	}
	toBob, toAlice := payments[0], payments[1]
	if toAlice.PaidBy.ID != alice.ID || toAlice.Amount != -2000 || toBob.PaidBy.ID != bob.ID || toBob.Amount != -1000 {
		t.Fatalf("refunds = %+v, want -2000 to User %d and -1000 to User %d", payments[:2], alice.ID, bob.ID)
	}
	assertTransfer(t, db, toAlice.TransferID, f.AccountID, *alice.WalletAccountID, 2000, "Refund for Ann Smith")
	assertTransfer(t, db, toBob.TransferID, f.AccountID, *bob.WalletAccountID, 1000, "Refund for Ann Smith")

	updated, err := repo.GetForUser(t.Context(), f.ID, bob.ID)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if updated.ChildrenCount != 1 || updated.CollectedAmount != 4500 {
		t.Fatalf("GetForUser = %d children, %d collected, want 1 and 4500", updated.ChildrenCount, updated.CollectedAmount)
	}
}

func TestRemovingChildWithoutPaymentsRefundsNothing(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createPayer(t, db, 10000)
	classID := createClass(t, db, createUser(t, db))
	f := createFundraiser(t, repo, classID)
	ann, ben := createChild(t, db, parent.ID, "Ann"), createChild(t, db, parent.ID, "Ben")
	joinClass(t, db, ann, classID, parent.ID, &startDate)
	joinClass(t, db, ben, classID, parent.ID, &startDate)
	if _, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 4500)); err != nil {
		t.Fatalf("Pay: %v", err)
	}

	if err := class.NewClassRepository(db).RemoveChild(t.Context(), classID, ben); err != nil {
		t.Fatalf("RemoveChild: %v", err)
	}

	if n := count(t, db, "fundraiser_payments"); n != 1 {
		t.Fatalf("fundraiser_payments = %d, want only the payment for Ann", n)
	}
	assertBalance(t, db, f.AccountID, 4500)
}

func TestUpdateMissingFundraiser(t *testing.T) {
	db := dbtest.DB(t)

	_, err := fundraiser.NewFundraiserRepository(db).Update(t.Context(), 999, newFundraiser(1, 4500))
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("Update error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestChildrenWithPaidAmounts(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent, other := createUser(t, db), createUser(t, db)
	classID := createClass(t, db, createUser(t, db))
	zoe, ann, ben := createChild(t, db, parent, "Zoe"), createChild(t, db, parent, "Ann"), createChild(t, db, other, "Ben")
	pending := createChild(t, db, other, "Eve")
	for _, id := range []int64{zoe, ann} {
		joinClass(t, db, id, classID, parent, &startDate)
	}
	joinClass(t, db, ben, classID, other, &startDate)
	joinClass(t, db, pending, classID, other, nil)
	f := createFundraiser(t, repo, classID)
	pay(t, db, f, ann, 1000)
	pay(t, db, f, ann, 2500)
	pay(t, db, f, zoe, 4500)
	pay(t, db, createFundraiser(t, repo, classID), ben, 4500)

	list, err := repo.ListChildren(t.Context(), f.ID)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	want := []fundraiser.Child{{Child: model.Child{ID: ann}, PaidAmount: 3500}, {Child: model.Child{ID: ben}, PaidAmount: 0}, {Child: model.Child{ID: zoe}, PaidAmount: 4500}}
	if len(list) != len(want) {
		t.Fatalf("ListChildren = %+v, want %d approved Children", list, len(want))
	}
	for i, c := range list {
		if c.ID != want[i].ID || c.PaidAmount != want[i].PaidAmount {
			t.Fatalf("ListChildren[%d] = Child %d paid %d, want Child %d paid %d", i, c.ID, c.PaidAmount, want[i].ID, want[i].PaidAmount)
		}
	}

	got, err := repo.GetForUser(t.Context(), f.ID, parent)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if got.ChildrenCount != 3 || got.CollectedAmount != 8000 || got.TargetAmount() != 13500 {
		t.Fatalf("GetForUser totals = %d children, %d collected, %d target, want 3, 8000 and 13500", got.ChildrenCount, got.CollectedAmount, got.TargetAmount())
	}
}

func TestSetLogoIDReturnsThePreviousOne(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	first, second := "first-logo", "second-logo"

	for _, step := range []struct {
		logoID *string
		want   *string
	}{{&first, nil}, {&second, &first}, {nil, &second}} {
		old, err := repo.SetLogoID(t.Context(), f.ID, step.logoID)
		if err != nil {
			t.Fatalf("SetLogoID: %v", err)
		}
		if (old == nil) != (step.want == nil) || (old != nil && *old != *step.want) {
			t.Fatalf("SetLogoID returned %v, want %v", old, step.want)
		}
	}

	if _, err := repo.SetLogoID(t.Context(), 999, &first); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("SetLogoID on missing Fundraiser error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestPayInPartsAndGetTheChangeBack(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createPayer(t, db, 10000)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	ann := createChild(t, db, parent.ID, "Ann")
	joinClass(t, db, ann, f.ClassID, parent.ID, &startDate)

	first, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 1000))
	if err != nil {
		t.Fatalf("Pay: %v", err)
	}
	if first.ID == 0 || first.Amount != 1000 || first.Change != 0 || first.PaidAmount != 1000 {
		t.Fatalf("first Pay = %+v, want 1000 counted and no change", first)
	}
	if first.Child.ID != ann || first.PaidBy.ID != parent.ID || first.Fundraiser.AmountPerChild != 4500 {
		t.Fatalf("first Pay = %+v, want Child %d, payer %d and the Fundraiser loaded", first, ann, parent.ID)
	}

	second, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 5000))
	if err != nil {
		t.Fatalf("Pay: %v", err)
	}
	if second.Amount != 3500 || second.Change != 1500 || second.PaidAmount != 4500 {
		t.Fatalf("second Pay = %+v, want 3500 counted, 1500 change and 4500 paid", second)
	}
	assertTransfer(t, db, second.TransferID, *parent.WalletAccountID, f.AccountID, 5000, "Payment for Ann Smith")
	change, err := gorm.G[model.Transfer](db).
		Order("id DESC").
		First(t.Context())
	if err != nil {
		t.Fatalf("get change transfer: %v", err)
	}
	assertTransfer(t, db, change.ID, f.AccountID, *parent.WalletAccountID, 1500, "Change for Ann Smith")
	assertBalance(t, db, *parent.WalletAccountID, 5500)
	assertBalance(t, db, f.AccountID, 4500)

	if _, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 100)); !errors.Is(err, fundraiser.ErrAlreadyPaid) {
		t.Fatalf("Pay after the whole amount error = %v, want %v", err, fundraiser.ErrAlreadyPaid)
	}
	assertBalance(t, db, *parent.WalletAccountID, 5500)
	if n := count(t, db, "fundraiser_payments"); n != 2 {
		t.Fatalf("payments = %d, want 2", n)
	}
}

func TestPayNeedsTheWholeAmountInTheWallet(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createPayer(t, db, 3000)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	ann := createChild(t, db, parent.ID, "Ann")
	joinClass(t, db, ann, f.ClassID, parent.ID, &startDate)

	if _, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 4500)); !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("Pay of more than the balance error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}
	if _, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 1000)); err != nil {
		t.Fatalf("Pay: %v", err)
	}
	if _, err := repo.Pay(t.Context(), payParams(f, ann, parent.ID, 5000)); !errors.Is(err, ledger.ErrInsufficientFunds) {
		t.Fatalf("Pay with change of more than the balance error = %v, want %v", err, ledger.ErrInsufficientFunds)
	}

	assertBalance(t, db, *parent.WalletAccountID, 2000)
	assertBalance(t, db, f.AccountID, 1000)
	if n := count(t, db, "fundraiser_payments"); n != 1 {
		t.Fatalf("payments = %d, want only the one that succeeded", n)
	}
}

func TestPayForChildOutsideTheClass(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createPayer(t, db, 10000)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	pending, otherClass := createChild(t, db, parent.ID, "Ann"), createChild(t, db, parent.ID, "Ben")
	joinClass(t, db, pending, f.ClassID, parent.ID, nil)
	joinClass(t, db, otherClass, createClass(t, db, createUser(t, db)), parent.ID, &startDate)

	for name, childID := range map[string]int64{"pending": pending, "other class": otherClass, "missing": 999} {
		if _, err := repo.Pay(t.Context(), payParams(f, childID, parent.ID, 1000)); !errors.Is(err, fundraiser.ErrChildNotInClass) {
			t.Fatalf("Pay for a %s Child error = %v, want %v", name, err, fundraiser.ErrChildNotInClass)
		}
	}
	missing := &model.Fundraiser{ID: 999}
	if _, err := repo.Pay(t.Context(), payParams(missing, pending, parent.ID, 1000)); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("Pay into a missing Fundraiser error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
	assertBalance(t, db, *parent.WalletAccountID, 10000)
}

func TestConcurrentPaymentsForOneChildPayOnce(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createPayer(t, db, 50000)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	ann := createChild(t, db, parent.ID, "Ann")
	joinClass(t, db, ann, f.ClassID, parent.ID, &startDate)

	const workers = 10
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			_, errs[i] = repo.Pay(t.Context(), payParams(f, ann, parent.ID, 4500))
		})
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, fundraiser.ErrAlreadyPaid):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d payments succeeded, want 1", succeeded)
	}
	assertBalance(t, db, *parent.WalletAccountID, 45500)
	assertBalance(t, db, f.AccountID, 4500)
}

func TestListPaymentsShowsWhoPaidForWhom(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	alice, bob := createPayer(t, db, 10000), createPayer(t, db, 10000)
	classID := createClass(t, db, createUser(t, db))
	f, other := createFundraiser(t, repo, classID), createFundraiser(t, repo, classID)
	ann, ben := createChild(t, db, alice.ID, "Ann"), createChild(t, db, bob.ID, "Ben")
	joinClass(t, db, ann, classID, alice.ID, &startDate)
	joinClass(t, db, ben, classID, bob.ID, &startDate)

	var want []*fundraiser.PayResult
	for _, p := range []fundraiser.PayParams{payParams(f, ann, alice.ID, 2000), payParams(f, ann, bob.ID, 2500), payParams(f, ben, bob.ID, 4500)} {
		payment, err := repo.Pay(t.Context(), p)
		if err != nil {
			t.Fatalf("Pay: %v", err)
		}
		want = append([]*fundraiser.PayResult{payment}, want...)
	}
	if _, err := repo.Pay(t.Context(), payParams(other, ben, alice.ID, 1000)); err != nil {
		t.Fatalf("Pay into another Fundraiser: %v", err)
	}

	list, err := repo.ListPayments(t.Context(), f.ID)
	if err != nil {
		t.Fatalf("ListPayments: %v", err)
	}
	if len(list) != len(want) {
		t.Fatalf("ListPayments = %+v, want %d payments", list, len(want))
	}
	for i, p := range list {
		if p.ID != want[i].ID || p.Amount != want[i].Amount || p.Child.ID != want[i].ChildID || p.PaidBy.ID != want[i].PaidBy.ID || p.CreatedAt.IsZero() {
			t.Fatalf("ListPayments[%d] = %+v, want payment %d of %d for Child %d by User %d", i, p, want[i].ID, want[i].Amount, want[i].ChildID, want[i].PaidBy.ID)
		}
	}
}

var users int

func createUser(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	users++
	u := model.User{FirstName: "First", LastName: "Last", Email: fmt.Sprintf("user%d@example.com", users), PasswordHash: "hash"}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u.ID
}

func createClass(t *testing.T, db *gorm.DB, treasurer int64) int64 {
	t.Helper()
	c, err := class.NewClassRepository(db).Create(t.Context(), treasurer, model.Class{Name: "3B", School: "SP 12", RequiresApproval: true})
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	return c.ID
}

func createChild(t *testing.T, db *gorm.DB, parent int64, name string) int64 {
	t.Helper()
	c := model.Child{FirstName: name, LastName: "Smith", BirthDate: time.Date(2018, 5, 1, 0, 0, 0, 0, time.UTC), Parents: []model.User{{ID: parent}}}
	err := db.
		Omit("Parents.*").
		Create(&c).
		Error
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	return c.ID
}

func joinClass(t *testing.T, db *gorm.DB, childID, classID, parent int64, joinedAt *time.Time) {
	t.Helper()
	m := model.ClassMembership{ChildID: childID, ClassID: classID, RequestedByID: parent, RequestedAt: startDate, JoinedAt: joinedAt}
	err := db.
		Omit("Child", "Class", "RequestedBy").
		Create(&m).
		Error
	if err != nil {
		t.Fatalf("join class: %v", err)
	}
}

func newFundraiser(classID, amountPerChild int64) model.Fundraiser {
	return model.Fundraiser{ClassID: classID, Goal: "Theatre trip", Description: "Tickets and the bus", StartDate: startDate, EndDate: endDate, AmountPerChild: amountPerChild}
}

func createFundraiser(t *testing.T, repo fundraiser.FundraiserRepository, classID int64) *model.Fundraiser {
	t.Helper()
	f, err := repo.Create(t.Context(), newFundraiser(classID, 4500))
	if err != nil {
		t.Fatalf("create fundraiser: %v", err)
	}
	return f
}

func pay(t *testing.T, db *gorm.DB, f *model.Fundraiser, childID, amount int64) {
	t.Helper()
	transfer, err := ledger.New(db).Deposit(t.Context(), f.AccountID, amount, "Payment")
	if err != nil {
		t.Fatalf("deposit payment: %v", err)
	}
	p := model.FundraiserPayment{FundraiserID: f.ID, ChildID: childID, TransferID: transfer.ID, Amount: amount}
	err = db.
		Omit("Fundraiser", "Child", "Transfer").
		Create(&p).
		Error
	if err != nil {
		t.Fatalf("create payment: %v", err)
	}
}

func createPayer(t *testing.T, db *gorm.DB, balance int64) *model.User {
	t.Helper()
	users++
	u, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{
		FirstName:    "Pay",
		LastName:     "Er",
		Email:        fmt.Sprintf("user%d@example.com", users),
		PasswordHash: "hash",
	})
	if err != nil {
		t.Fatalf("create user with a wallet: %v", err)
	}
	if _, err := ledger.New(db).Deposit(t.Context(), *u.WalletAccountID, balance, "Wallet top-up"); err != nil {
		t.Fatalf("top up wallet: %v", err)
	}
	return u
}

func payParams(f *model.Fundraiser, childID, paidByID, amount int64) fundraiser.PayParams {
	return fundraiser.PayParams{FundraiserID: f.ID, ChildID: childID, PaidByID: paidByID, Amount: amount}
}

func assertBalance(t *testing.T, db *gorm.DB, accountID, want int64) {
	t.Helper()
	account, err := ledger.New(db).GetAccount(t.Context(), accountID)
	if err != nil {
		t.Fatalf("get account: %v", err)
	}
	if account.Balance != want {
		t.Fatalf("balance of Account %d = %d, want %d", accountID, account.Balance, want)
	}
}

func assertTransfer(t *testing.T, db *gorm.DB, id, from, to, amount int64, details string) {
	t.Helper()
	transfer, err := gorm.G[model.Transfer](db).
		Where("id = ?", id).
		First(t.Context())
	if err != nil {
		t.Fatalf("get transfer: %v", err)
	}
	if *transfer.FromAccountID != from || *transfer.ToAccountID != to || transfer.Amount != amount {
		t.Fatalf("Transfer %d = %d from %d to %d, want %d from %d to %d", id, transfer.Amount, *transfer.FromAccountID, *transfer.ToAccountID, amount, from, to)
	}
	if transfer.Kind != model.TransferKindTransfer || transfer.Title != "Theatre trip" || transfer.Details != details {
		t.Fatalf("Transfer %d = %s %q %q, want a transfer titled %q with %q", id, transfer.Kind, transfer.Title, transfer.Details, "Theatre trip", details)
	}
}

func count(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	err := db.
		Table(table).
		Count(&n).
		Error
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
