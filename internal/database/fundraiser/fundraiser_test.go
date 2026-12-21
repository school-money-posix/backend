package fundraiser_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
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

func TestUpdateKeepsAmountPerChildAfterFirstPayment(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	parent := createUser(t, db)
	f := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	pay(t, db, f, createChild(t, db, parent, "Ann"), parent, 1000)

	changed := newFundraiser(f.ClassID, 5000)
	if _, err := repo.Update(t.Context(), f.ID, changed); !errors.Is(err, fundraiser.ErrAmountPerChildLocked) {
		t.Fatalf("Update of amount per child error = %v, want %v", err, fundraiser.ErrAmountPerChildLocked)
	}

	changed.AmountPerChild, changed.Goal = f.AmountPerChild, "Cinema"
	updated, err := repo.Update(t.Context(), f.ID, changed)
	if err != nil {
		t.Fatalf("Update with the same amount per child: %v", err)
	}
	if updated.Goal != "Cinema" || updated.AmountPerChild != f.AmountPerChild || updated.CollectedAmount != 1000 {
		t.Fatalf("Update = %+v, want the new goal and the old amount per child", updated)
	}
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
	pay(t, db, f, ann, parent, 1000)
	pay(t, db, f, ann, other, 2500)
	pay(t, db, f, zoe, parent, 4500)
	pay(t, db, createFundraiser(t, repo, classID), ben, other, 4500)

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

func pay(t *testing.T, db *gorm.DB, f *model.Fundraiser, childID, paidByID, amount int64) {
	t.Helper()
	transfer, err := ledger.New(db).Deposit(t.Context(), f.AccountID, amount, "Payment")
	if err != nil {
		t.Fatalf("deposit payment: %v", err)
	}
	p := model.FundraiserPayment{FundraiserID: f.ID, ChildID: childID, PaidByID: paidByID, TransferID: transfer.ID, Amount: amount}
	err = db.
		Omit("Fundraiser", "Child", "PaidBy", "Transfer").
		Create(&p).
		Error
	if err != nil {
		t.Fatalf("create payment: %v", err)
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
