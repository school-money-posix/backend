package class_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestCreateMakesCreatorTheTreasurer(t *testing.T) {
	db := dbtest.DB(t)
	treasurer := createUser(t, db)
	before := time.Now().Add(-time.Second)

	created, err := class.NewClassRepository(db).Create(t.Context(), treasurer, newClass("3B", true))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == 0 || created.Name != "3B" || created.School != "SP 12" || !created.RequiresApproval {
		t.Fatalf("Create = %+v, want a saved Class 3B at SP 12 that requires approval", created)
	}
	if created.TreasurerID != treasurer || created.Treasurer.ID != treasurer || created.Treasurer.FirstName != "First" {
		t.Fatalf("Create Treasurer = %d %+v, want User %d loaded", created.TreasurerID, created.Treasurer, treasurer)
	}
	if len(created.AccessCode) != 6 || created.AccessCodeGeneratedAt.Before(before) {
		t.Fatalf("Create access code = %q generated %v, want a fresh 6-character code", created.AccessCode, created.AccessCodeGeneratedAt)
	}
}

func TestCreateKeepsRequiresApprovalFalse(t *testing.T) {
	db := dbtest.DB(t)

	created, err := class.NewClassRepository(db).Create(t.Context(), createUser(t, db), newClass("3B", false))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.RequiresApproval {
		t.Fatalf("Create RequiresApproval = true, want false")
	}
}

func TestCreateRetriesTakenAccessCode(t *testing.T) {
	db := dbtest.DB(t)
	treasurer := createUser(t, db)
	if _, err := class.NewWithAccessCodes(db, "AAAAAA").Create(t.Context(), treasurer, newClass("3A", true)); err != nil {
		t.Fatalf("create class with taken code: %v", err)
	}

	created, err := class.NewWithAccessCodes(db, "AAAAAA", "BBBBBB").Create(t.Context(), treasurer, newClass("3B", true))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.AccessCode != "BBBBBB" {
		t.Fatalf("Create access code = %q, want %q", created.AccessCode, "BBBBBB")
	}
}

func TestCreateGivesUpAfterRepeatedCollisions(t *testing.T) {
	db := dbtest.DB(t)
	treasurer := createUser(t, db)
	if _, err := class.NewWithAccessCodes(db, "AAAAAA").Create(t.Context(), treasurer, newClass("3A", true)); err != nil {
		t.Fatalf("create class with taken code: %v", err)
	}

	if _, err := class.NewWithAccessCodes(db, "AAAAAA").Create(t.Context(), treasurer, newClass("3B", true)); err == nil {
		t.Fatal("Create succeeded with only taken access codes available")
	}
	if n := count(t, db, "classes"); n != 1 {
		t.Fatalf("classes after failed Create = %d, want 1", n)
	}
}

func TestCreateWithUnknownTreasurerLeavesNoClass(t *testing.T) {
	db := dbtest.DB(t)

	_, err := class.NewClassRepository(db).Create(t.Context(), 999, newClass("3B", true))
	if !errors.Is(err, gorm.ErrForeignKeyViolated) {
		t.Fatalf("Create error = %v, want %v", err, gorm.ErrForeignKeyViolated)
	}
	if n := count(t, db, "classes"); n != 0 {
		t.Fatalf("classes after failed Create = %d, want 0", n)
	}
}

func TestUserSeesOnlyOwnClasses(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewClassRepository(db)
	alice, bob := createUser(t, db), createUser(t, db)
	first := createClass(t, repo, alice, "3B")
	other := createClass(t, repo, bob, "2A")
	second := createClass(t, repo, alice, "1A")

	list, err := repo.ListForUser(t.Context(), alice)
	if err != nil {
		t.Fatalf("ListForUser: %v", err)
	}
	if len(list) != 2 || list[0].ID != first || list[1].ID != second {
		t.Fatalf("ListForUser = %+v, want Classes %d and %d", list, first, second)
	}
	if list[0].Treasurer.ID != alice {
		t.Fatalf("ListForUser Treasurer = %+v, want User %d loaded", list[0].Treasurer, alice)
	}

	got, err := repo.GetForUser(t.Context(), first, alice)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if got.ID != first || got.Name != "3B" || got.Treasurer.ID != alice {
		t.Fatalf("GetForUser = %+v, want Class %d with Treasurer %d", got, first, alice)
	}

	for _, id := range []int64{other, 999} {
		if _, err := repo.GetForUser(t.Context(), id, alice); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("GetForUser(%d) error = %v, want %v", id, err, gorm.ErrRecordNotFound)
		}
	}
}

func TestListForUserWithoutClasses(t *testing.T) {
	db := dbtest.DB(t)

	list, err := class.NewClassRepository(db).ListForUser(t.Context(), createUser(t, db))
	if err != nil || len(list) != 0 {
		t.Fatalf("ListForUser = %+v, %v, want no Classes", list, err)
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

func createClass(t *testing.T, repo class.ClassRepository, treasurer int64, name string) int64 {
	t.Helper()
	c, err := repo.Create(t.Context(), treasurer, newClass(name, true))
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	return c.ID
}

func newClass(name string, requiresApproval bool) model.Class {
	return model.Class{Name: name, School: "SP 12", RequiresApproval: requiresApproval}
}

func count(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	if err := db.Table(table).Count(&n).Error; err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
