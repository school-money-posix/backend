package child_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/child"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestCreateMakesCreatorTheFirstParent(t *testing.T) {
	db := dbtest.DB(t)
	parent := createUser(t, db)

	created, err := child.NewChildRepository(db).Create(t.Context(), parent, newChild("Ann"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == 0 || len(created.Parents) != 1 || created.Parents[0].ID != parent {
		t.Fatalf("Create = %+v, want a saved Child with Parent %d", created, parent)
	}
}

func TestCreateWithUnknownParentLeavesNoChild(t *testing.T) {
	db := dbtest.DB(t)

	_, err := child.NewChildRepository(db).Create(t.Context(), 999, newChild("Ann"))
	if !errors.Is(err, gorm.ErrForeignKeyViolated) {
		t.Fatalf("Create error = %v, want %v", err, gorm.ErrForeignKeyViolated)
	}
	if n := count(t, db, "children"); n != 0 {
		t.Fatalf("children after failed Create = %d, want 0", n)
	}
}

func TestParentSeesOnlyOwnChildren(t *testing.T) {
	db := dbtest.DB(t)
	repo := child.NewChildRepository(db)
	alice, bob := createUser(t, db), createUser(t, db)
	ann := createChild(t, repo, alice, "Ann")
	createChild(t, repo, bob, "Ben")

	list, err := repo.ListByParent(t.Context(), alice)
	if err != nil {
		t.Fatalf("ListByParent: %v", err)
	}
	if len(list) != 1 || list[0].ID != ann {
		t.Fatalf("ListByParent = %+v, want only Child %d", list, ann)
	}

	for _, id := range []int64{ann, 999} {
		if _, err := repo.GetForParent(t.Context(), id, bob); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("GetForParent(%d) by non-Parent error = %v, want %v", id, err, gorm.ErrRecordNotFound)
		}
	}
}

func TestAddParentSharesTheChild(t *testing.T) {
	db := dbtest.DB(t)
	repo := child.NewChildRepository(db)
	alice, bob := createUser(t, db), createUser(t, db)
	ann := createChild(t, repo, alice, "Ann")

	if err := repo.AddParent(t.Context(), ann, bob); err != nil {
		t.Fatalf("AddParent: %v", err)
	}

	got, err := repo.GetForParent(t.Context(), ann, bob)
	if err != nil {
		t.Fatalf("GetForParent by new Parent: %v", err)
	}
	if len(got.Parents) != 2 || got.Parents[0].ID != alice || got.Parents[1].ID != bob {
		t.Fatalf("Parents = %+v, want %d and %d", got.Parents, alice, bob)
	}
}

func TestAddParentTwiceIsDuplicate(t *testing.T) {
	db := dbtest.DB(t)
	repo := child.NewChildRepository(db)
	alice, bob := createUser(t, db), createUser(t, db)
	ann := createChild(t, repo, alice, "Ann")
	if err := repo.AddParent(t.Context(), ann, bob); err != nil {
		t.Fatalf("AddParent: %v", err)
	}

	for _, user := range []int64{alice, bob} {
		if err := repo.AddParent(t.Context(), ann, user); !errors.Is(err, gorm.ErrDuplicatedKey) {
			t.Fatalf("AddParent(%d) again error = %v, want %v", user, err, gorm.ErrDuplicatedKey)
		}
	}
}

func TestDeleteRemovesParentLinks(t *testing.T) {
	db := dbtest.DB(t)
	repo := child.NewChildRepository(db)
	alice, bob := createUser(t, db), createUser(t, db)
	ann := createChild(t, repo, alice, "Ann")
	if err := repo.AddParent(t.Context(), ann, bob); err != nil {
		t.Fatalf("AddParent: %v", err)
	}
	avatar := "avatar-1"
	if _, err := repo.SetAvatarID(t.Context(), ann, &avatar); err != nil {
		t.Fatalf("SetAvatarID: %v", err)
	}

	old, err := repo.Delete(t.Context(), ann)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if old == nil || *old != avatar {
		t.Fatalf("Delete avatar = %v, want %q", old, avatar)
	}
	if n := count(t, db, "child_parents"); n != 0 {
		t.Fatalf("Parent links after Delete = %d, want 0", n)
	}
	if _, err := repo.Delete(t.Context(), ann); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("second Delete error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestParentSeesTheClassOfTheChild(t *testing.T) {
	db := dbtest.DB(t)
	repo := child.NewChildRepository(db)
	alice := createUser(t, db)
	ann, ben := createChild(t, repo, alice, "Ann"), createChild(t, repo, alice, "Ben")
	joinClass(t, db, ann, alice, false)

	list, err := repo.ListByParent(t.Context(), alice)
	if err != nil {
		t.Fatalf("ListByParent: %v", err)
	}
	if len(list) != 2 || list[0].Membership == nil || list[0].Membership.Class.Name != "3B" || list[1].Membership != nil {
		t.Fatalf("ListByParent = %+v, want only Child %d in Class 3B", list, ann)
	}

	for id, inClass := range map[int64]bool{ann: true, ben: false} {
		got, err := repo.GetForParent(t.Context(), id, alice)
		if err != nil {
			t.Fatalf("GetForParent: %v", err)
		}
		if (got.Membership != nil) != inClass {
			t.Fatalf("GetForParent(%d) Membership = %+v, want in a class: %v", id, got.Membership, inClass)
		}
	}
}

func TestDeleteChildInClass(t *testing.T) {
	tests := map[string]struct {
		requiresApproval bool
		wantErr          error
		left             int64
	}{
		"member cannot be deleted":                  {false, gorm.ErrForeignKeyViolated, 1},
		"pending request is deleted with the child": {true, nil, 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			db := dbtest.DB(t)
			repo := child.NewChildRepository(db)
			alice := createUser(t, db)
			ann := createChild(t, repo, alice, "Ann")
			joinClass(t, db, ann, alice, tt.requiresApproval)

			if _, err := repo.Delete(t.Context(), ann); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Delete error = %v, want %v", err, tt.wantErr)
			}
			for _, table := range []string{"children", "child_parents", "class_memberships"} {
				if n := count(t, db, table); n != tt.left {
					t.Fatalf("%s after Delete = %d, want %d", table, n, tt.left)
				}
			}
		})
	}
}

func TestSetAvatarIDReturnsThePreviousOne(t *testing.T) {
	db := dbtest.DB(t)
	repo := child.NewChildRepository(db)
	ann := createChild(t, repo, createUser(t, db), "Ann")
	first, second := "avatar-1", "avatar-2"

	for _, step := range []struct {
		set  *string
		want *string
	}{{&first, nil}, {&second, &first}, {nil, &second}} {
		old, err := repo.SetAvatarID(t.Context(), ann, step.set)
		if err != nil {
			t.Fatalf("SetAvatarID: %v", err)
		}
		if (old == nil) != (step.want == nil) || (old != nil && *old != *step.want) {
			t.Fatalf("SetAvatarID old = %v, want %v", old, step.want)
		}
	}
	if _, err := repo.SetAvatarID(t.Context(), 999, &first); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("SetAvatarID on missing Child error = %v, want %v", err, gorm.ErrRecordNotFound)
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

func createChild(t *testing.T, repo child.ChildRepository, parent int64, name string) int64 {
	t.Helper()
	c, err := repo.Create(t.Context(), parent, newChild(name))
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	return c.ID
}

func joinClass(t *testing.T, db *gorm.DB, childID, userID int64, requiresApproval bool) {
	t.Helper()
	repo := class.NewClassRepository(db)
	c, err := repo.Create(t.Context(), userID, model.Class{Name: "3B", School: "SP 12", RequiresApproval: requiresApproval})
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	if _, err := repo.Join(t.Context(), childID, userID, c.AccessCode); err != nil {
		t.Fatalf("join class: %v", err)
	}
}

func newChild(name string) model.Child {
	return model.Child{FirstName: name, LastName: "Smith", BirthDate: time.Date(2018, 5, 1, 0, 0, 0, 0, time.UTC)}
}

func count(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	if err := db.Table(table).Count(&n).Error; err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
