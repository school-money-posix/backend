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
