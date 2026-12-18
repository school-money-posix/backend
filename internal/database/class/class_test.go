package class_test

import (
	"context"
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

func TestRegenerateAccessCodeReplacesTheOldOne(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewWithAccessCodes(db, "AAAAAA", "BBBBBB")
	created, err := repo.Create(t.Context(), createUser(t, db), newClass("3B", true))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	updated, err := repo.RegenerateAccessCode(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("RegenerateAccessCode: %v", err)
	}
	if updated.ID != created.ID || updated.AccessCode != "BBBBBB" || !updated.AccessCodeGeneratedAt.After(created.AccessCodeGeneratedAt) {
		t.Fatalf("RegenerateAccessCode = %+v, want Class %d with code BBBBBB generated after %v", updated, created.ID, created.AccessCodeGeneratedAt)
	}
	if updated.Name != "3B" || updated.TreasurerID != created.TreasurerID {
		t.Fatalf("RegenerateAccessCode = %+v, want the other fields unchanged", updated)
	}
	if n := countWhere(t, db, "classes", "access_code = ?", "AAAAAA"); n != 0 {
		t.Fatalf("classes with the old code = %d, want 0", n)
	}
}

func TestRegenerateAccessCodeRetriesTakenCode(t *testing.T) {
	db := dbtest.DB(t)
	treasurer := createUser(t, db)
	if _, err := class.NewWithAccessCodes(db, "AAAAAA").Create(t.Context(), treasurer, newClass("3A", true)); err != nil {
		t.Fatalf("create class with taken code: %v", err)
	}
	second, err := class.NewWithAccessCodes(db, "BBBBBB").Create(t.Context(), treasurer, newClass("3B", true))
	if err != nil {
		t.Fatalf("create second class: %v", err)
	}

	updated, err := class.NewWithAccessCodes(db, "AAAAAA", "CCCCCC").RegenerateAccessCode(t.Context(), second.ID)
	if err != nil {
		t.Fatalf("RegenerateAccessCode: %v", err)
	}
	if updated.AccessCode != "CCCCCC" {
		t.Fatalf("RegenerateAccessCode code = %q, want %q", updated.AccessCode, "CCCCCC")
	}
}

func TestRegenerateAccessCodeGivesUpAfterRepeatedCollisions(t *testing.T) {
	db := dbtest.DB(t)
	treasurer := createUser(t, db)
	if _, err := class.NewWithAccessCodes(db, "AAAAAA").Create(t.Context(), treasurer, newClass("3A", true)); err != nil {
		t.Fatalf("create class with taken code: %v", err)
	}
	second, err := class.NewWithAccessCodes(db, "BBBBBB").Create(t.Context(), treasurer, newClass("3B", true))
	if err != nil {
		t.Fatalf("create second class: %v", err)
	}

	if _, err := class.NewWithAccessCodes(db, "AAAAAA").RegenerateAccessCode(t.Context(), second.ID); err == nil {
		t.Fatal("RegenerateAccessCode succeeded with only taken access codes available")
	}
	if n := countWhere(t, db, "classes", "id = ? AND access_code = ?", second.ID, "BBBBBB"); n != 1 {
		t.Fatalf("second class kept its code: %d rows, want 1", n)
	}
}

func TestRegenerateAccessCodeOfMissingClass(t *testing.T) {
	_, err := class.NewClassRepository(dbtest.DB(t)).RegenerateAccessCode(t.Context(), 999)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("RegenerateAccessCode error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestJoinFollowsRequiresApproval(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewClassRepository(db)
	parent := createUser(t, db)

	for _, requiresApproval := range []bool{true, false} {
		c, err := repo.Create(t.Context(), parent, newClass("3B", requiresApproval))
		if err != nil {
			t.Fatalf("Create: %v", err)
		}

		m, err := repo.Join(t.Context(), createChild(t, db), parent, c.AccessCode)
		if err != nil {
			t.Fatalf("Join: %v", err)
		}
		if m.Class.ID != c.ID || m.RequestedByID != parent || m.RequestedAt.IsZero() {
			t.Fatalf("Join = %+v, want Class %d requested by User %d", m, c.ID, parent)
		}
		if pending := m.JoinedAt == nil; pending != requiresApproval {
			t.Fatalf("Join pending = %v, want %v", pending, requiresApproval)
		}
	}
}

func TestJoinWithUnknownCode(t *testing.T) {
	db := dbtest.DB(t)

	_, err := class.NewClassRepository(db).Join(t.Context(), createChild(t, db), createUser(t, db), "AAAAAA")
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("Join error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestChildJoinsOnlyOneClass(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewWithAccessCodes(db, "AAAAAA", "BBBBBB")
	parent, child := createUser(t, db), createChild(t, db)
	first := createClass(t, repo, parent, "3A")
	createClass(t, repo, parent, "3B")
	if _, err := repo.Join(t.Context(), child, parent, "AAAAAA"); err != nil {
		t.Fatalf("Join: %v", err)
	}

	for _, code := range []string{"AAAAAA", "BBBBBB"} {
		if _, err := repo.Join(t.Context(), child, parent, code); !errors.Is(err, gorm.ErrDuplicatedKey) {
			t.Fatalf("second Join with %s error = %v, want %v", code, err, gorm.ErrDuplicatedKey)
		}
	}
	if n := countWhere(t, db, "class_memberships", "child_id = ? AND class_id = ?", child, first); n != 1 {
		t.Fatalf("memberships in the first class = %d, want 1", n)
	}
}

func TestJoinWithMissingChild(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewWithAccessCodes(db, "AAAAAA")
	parent := createUser(t, db)
	createClass(t, repo, parent, "3B")

	if _, err := repo.Join(t.Context(), 999, parent, "AAAAAA"); !errors.Is(err, gorm.ErrForeignKeyViolated) {
		t.Fatalf("Join error = %v, want %v", err, gorm.ErrForeignKeyViolated)
	}
}

func TestParentSeesClassesOfTheirChildren(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewWithAccessCodes(db, "AAAAAA", "BBBBBB", "CCCCCC")
	treasurer, parent, stranger := createUser(t, db), createUser(t, db), createUser(t, db)
	open, err := repo.Create(t.Context(), treasurer, newClass("3B", false))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	gated := createClass(t, repo, treasurer, "1A")
	createClass(t, repo, treasurer, "2C")
	ann, ben := createChild(t, db, parent), createChild(t, db, parent)
	join(t, repo, ann, parent, "AAAAAA")
	join(t, repo, createChild(t, db, stranger), stranger, "AAAAAA")
	join(t, repo, ben, parent, "BBBBBB")

	list, err := repo.ListForUser(t.Context(), parent)
	if err != nil {
		t.Fatalf("ListForUser: %v", err)
	}
	if len(list) != 2 || list[0].ID != open.ID || list[1].ID != gated {
		t.Fatalf("ListForUser = %+v, want Classes %d and %d", list, open.ID, gated)
	}
	if list[0].ChildrenCount != 2 || list[1].ChildrenCount != 0 {
		t.Fatalf("ChildrenCount = %d and %d, want 2 and 0 without the pending child", list[0].ChildrenCount, list[1].ChildrenCount)
	}
	for i, want := range []int64{ann, ben} {
		if m := list[i].Memberships; len(m) != 1 || m[0].Child.ID != want {
			t.Fatalf("Memberships of Class %d = %+v, want only own Child %d", list[i].ID, m, want)
		}
	}

	got, err := repo.GetForUser(t.Context(), open.ID, parent)
	if err != nil {
		t.Fatalf("GetForUser: %v", err)
	}
	if got.ChildrenCount != 2 || len(got.Memberships) != 1 {
		t.Fatalf("GetForUser = %+v, want 2 children, 1 of them own", got)
	}
	if _, err := repo.GetForUser(t.Context(), gated, parent); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("GetForUser of a pending Class error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestJoinRequests(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewWithAccessCodes(db, "AAAAAA", "BBBBBB")
	treasurer, parent := createUser(t, db), createUser(t, db)
	first, other := createClass(t, repo, treasurer, "3B"), createClass(t, repo, treasurer, "1A")
	ann, ben, eve := createChild(t, db, parent), createChild(t, db, parent), createChild(t, db, parent)
	join(t, repo, ben, parent, "AAAAAA")
	join(t, repo, ann, parent, "AAAAAA")
	join(t, repo, eve, parent, "BBBBBB")

	list, err := repo.ListJoinRequests(t.Context(), first)
	if err != nil {
		t.Fatalf("ListJoinRequests: %v", err)
	}
	if len(list) != 2 || list[0].Child.ID != ben || list[1].Child.ID != ann || list[0].RequestedBy.ID != parent {
		t.Fatalf("ListJoinRequests = %+v, want Children %d and %d requested by User %d", list, ben, ann, parent)
	}

	if err := repo.ApproveJoinRequest(t.Context(), first, ann); err != nil {
		t.Fatalf("ApproveJoinRequest: %v", err)
	}
	if err := repo.RejectJoinRequest(t.Context(), first, ben); err != nil {
		t.Fatalf("RejectJoinRequest: %v", err)
	}

	decisions := map[string]func(ctx context.Context, classID, childID int64) error{
		"approve": repo.ApproveJoinRequest,
		"reject":  repo.RejectJoinRequest,
	}
	for name, decide := range decisions {
		for _, id := range []int64{ann, ben, eve} {
			if err := decide(t.Context(), first, id); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("%s of Child %d without a request in this Class error = %v, want %v", name, id, err, gorm.ErrRecordNotFound)
			}
		}
	}
	if n := countWhere(t, db, "class_memberships", "class_id = ? AND child_id = ? AND joined_at IS NOT NULL", first, ann); n != 1 {
		t.Fatalf("approved memberships = %d, want 1", n)
	}
	if n := countWhere(t, db, "class_memberships", "class_id = ? AND child_id = ? AND joined_at IS NULL", other, eve); n != 1 {
		t.Fatalf("requests in the other Class = %d, want 1", n)
	}

	join(t, repo, ben, parent, "AAAAAA")
}

func TestClassChildren(t *testing.T) {
	db := dbtest.DB(t)
	repo := class.NewWithAccessCodes(db, "AAAAAA", "BBBBBB")
	treasurer, alice, bob := createUser(t, db), createUser(t, db), createUser(t, db)
	first, other := createClass(t, repo, treasurer, "3B"), createClass(t, repo, treasurer, "1A")
	ann, ben, eve := createChild(t, db, bob, alice), createChild(t, db, bob), createChild(t, db, bob)
	join(t, repo, ann, alice, "AAAAAA")
	join(t, repo, ben, bob, "AAAAAA")
	join(t, repo, eve, bob, "AAAAAA")
	for _, id := range []int64{ben, ann} {
		if err := repo.ApproveJoinRequest(t.Context(), first, id); err != nil {
			t.Fatalf("ApproveJoinRequest: %v", err)
		}
	}

	list, err := repo.ListChildren(t.Context(), first)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(list) != 2 || list[0].Child.ID != ben || list[1].Child.ID != ann {
		t.Fatalf("ListChildren = %+v, want Children %d and %d without the pending one", list, ben, ann)
	}
	if p := list[1].Child.Parents; len(p) != 2 || p[0].ID != alice || p[1].ID != bob {
		t.Fatalf("Parents = %+v, want Users %d and %d", p, alice, bob)
	}

	if err := repo.RemoveChild(t.Context(), other, ann); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("RemoveChild from another Class error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
	for name, id := range map[string]int64{"member": ann, "pending": eve} {
		if err := repo.RemoveChild(t.Context(), first, id); err != nil {
			t.Fatalf("RemoveChild of a %s Child: %v", name, err)
		}
	}
	if n := countWhere(t, db, "class_memberships", "child_id <> ?", ben); n != 0 {
		t.Fatalf("memberships of removed Children = %d, want 0", n)
	}
	if n := count(t, db, "children"); n != 3 {
		t.Fatalf("children after RemoveChild = %d, want 3", n)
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

func join(t *testing.T, repo class.ClassRepository, childID, userID int64, code string) {
	t.Helper()
	if _, err := repo.Join(t.Context(), childID, userID, code); err != nil {
		t.Fatalf("join class: %v", err)
	}
}

func createChild(t *testing.T, db *gorm.DB, parents ...int64) int64 {
	t.Helper()
	c := model.Child{FirstName: "Ann", LastName: "Smith", BirthDate: time.Date(2018, 5, 1, 0, 0, 0, 0, time.UTC)}
	for _, id := range parents {
		c.Parents = append(c.Parents, model.User{ID: id})
	}
	if err := db.Omit("Parents.*").Create(&c).Error; err != nil {
		t.Fatalf("create child: %v", err)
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

func countWhere(t *testing.T, db *gorm.DB, table, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.Table(table).Where(query, args...).Count(&n).Error; err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
