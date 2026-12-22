package admin_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestListUsersLeavesOutAdmins(t *testing.T) {
	db := dbtest.DB(t)
	createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	createAdmin(t, db)

	got, err := admin.NewAdminRepository(db).ListUsers(t.Context(), admin.ListUsersParams{Limit: 20})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if got.Total != 1 || len(got.Items) != 1 || got.Items[0].User.Email != "anna@example.com" {
		t.Fatalf("ListUsers = %d users %+v, want only Anna", got.Total, got.Items)
	}
}

func TestListUsersNewestFirstWithPaging(t *testing.T) {
	db := dbtest.DB(t)
	first := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	second := createUser(t, db, "Piotr", "Kowalski", "piotr@example.com")
	third := createUser(t, db, "Ewa", "Majewska", "ewa@example.com")
	setCreatedAt(t, db, first, time.Now().Add(-3*time.Hour))
	setCreatedAt(t, db, second, time.Now().Add(-2*time.Hour))
	setCreatedAt(t, db, third, time.Now().Add(-time.Hour))
	repo := admin.NewAdminRepository(db)

	page, err := repo.ListUsers(t.Context(), admin.ListUsersParams{Limit: 2})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if page.Total != 3 || ids(page) != [2]int64{third, second} {
		t.Fatalf("first page = total %d ids %v, want total 3 and [%d %d]", page.Total, ids(page), third, second)
	}
	rest, err := repo.ListUsers(t.Context(), admin.ListUsersParams{Limit: 2, Offset: 2})
	if err != nil {
		t.Fatalf("ListUsers offset: %v", err)
	}
	if len(rest.Items) != 1 || rest.Items[0].User.ID != first {
		t.Fatalf("second page = %+v, want only user %d", rest.Items, first)
	}
}

func TestListUsersSearch(t *testing.T) {
	db := dbtest.DB(t)
	createUser(t, db, "Anna", "Kowalska", "anna.k@gmail.com")
	createUser(t, db, "Piotr", "Kowalski", "piotr@wp.pl")
	createUser(t, db, "Ewa", "Majewska", "ewa_100%@onet.pl")
	repo := admin.NewAdminRepository(db)

	tests := []struct {
		search string
		want   []string
	}{
		{"kowal", []string{"Piotr", "Anna"}},
		{"ANNA K", []string{"Anna"}},
		{"gmail", []string{"Anna"}},
		{"  ewa ", []string{"Ewa"}},
		{"_100%", []string{"Ewa"}},
		{"%", []string{"Ewa"}},
		{"nobody", []string{}},
	}
	for _, tt := range tests {
		got, err := repo.ListUsers(t.Context(), admin.ListUsersParams{Search: tt.search, Limit: 20})
		if err != nil {
			t.Fatalf("ListUsers(%q): %v", tt.search, err)
		}
		names := []string{}
		for _, it := range got.Items {
			names = append(names, it.User.FirstName)
		}
		if got.Total != int64(len(tt.want)) || !slices.Equal(names, tt.want) {
			t.Errorf("ListUsers(%q) = %d %v, want %v", tt.search, got.Total, names, tt.want)
		}
	}
}

func TestListUsersByStatus(t *testing.T) {
	db := dbtest.DB(t)
	active := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	blocked := createUser(t, db, "Piotr", "Kowalski", "piotr@example.com")
	unblocked := createUser(t, db, "Ewa", "Majewska", "ewa@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)
	block(t, repo, blocked, adminID)
	block(t, repo, unblocked, adminID)
	if _, err := repo.UnblockUser(t.Context(), unblocked, adminID, "Explained"); err != nil {
		t.Fatalf("UnblockUser: %v", err)
	}

	tests := []struct {
		status admin.Status
		want   []int64
	}{
		{admin.StatusAny, []int64{unblocked, blocked, active}},
		{admin.StatusActive, []int64{unblocked, active}},
		{admin.StatusBlocked, []int64{blocked}},
	}
	for _, tt := range tests {
		got, err := repo.ListUsers(t.Context(), admin.ListUsersParams{Status: tt.status, Limit: 20})
		if err != nil {
			t.Fatalf("ListUsers(%q): %v", tt.status, err)
		}
		var gotIDs []int64
		for _, it := range got.Items {
			gotIDs = append(gotIDs, it.User.ID)
		}
		slices.Sort(gotIDs)
		want := slices.Sorted(slices.Values(tt.want))
		if got.Total != int64(len(want)) || !slices.Equal(gotIDs, want) {
			t.Errorf("ListUsers(%q) = %d %v, want %v", tt.status, got.Total, gotIDs, want)
		}
	}
}

func TestListUsersShowsActiveBlock(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)
	if _, err := repo.BlockUser(t.Context(), user, adminID, "First reason"); err != nil {
		t.Fatalf("BlockUser: %v", err)
	}
	if _, err := repo.UnblockUser(t.Context(), user, adminID, "Fine now"); err != nil {
		t.Fatalf("UnblockUser: %v", err)
	}
	if _, err := repo.BlockUser(t.Context(), user, adminID, "Second reason"); err != nil {
		t.Fatalf("BlockUser again: %v", err)
	}

	got, err := repo.ListUsers(t.Context(), admin.ListUsersParams{Limit: 20})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	b := got.Items[0].Block
	if b == nil || b.Reason != "Second reason" || b.BlockedAt.IsZero() || b.UnblockedAt != nil {
		t.Fatalf("Block = %+v, want the active block with reason %q", b, "Second reason")
	}
}

func TestListUsersRolesAndClasses(t *testing.T) {
	db := dbtest.DB(t)
	classes := class.NewClassRepository(db)
	treasurer := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	parent := createUser(t, db, "Piotr", "Kowalski", "piotr@example.com")
	both := createUser(t, db, "Ewa", "Majewska", "ewa@example.com")
	alone := createUser(t, db, "Marta", "Nowak", "marta@example.com")
	own3B := createClass(t, classes, treasurer, "3B", false)
	other1A := createClass(t, classes, both, "1A", false)
	waiting := createClass(t, classes, treasurer, "2C", true)
	join(t, db, classes, createChild(t, db, parent), parent, own3B)
	join(t, db, classes, createChild(t, db, parent), parent, own3B)
	join(t, db, classes, createChild(t, db, both), both, own3B)
	join(t, db, classes, createChild(t, db, both), both, other1A)
	pending := createChild(t, db, alone)
	if _, err := classes.Join(t.Context(), pending, alone, accessCode(t, db, waiting)); err != nil {
		t.Fatalf("join: %v", err)
	}

	got, err := admin.NewAdminRepository(db).ListUsers(t.Context(), admin.ListUsersParams{Limit: 20})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	byID := map[int64]admin.UserListItem{}
	for _, it := range got.Items {
		byID[it.User.ID] = it
	}
	tests := []struct {
		name        string
		id          int64
		isTreasurer bool
		classes     []string
	}{
		{"treasurer", treasurer, true, []string{"2C", "3B"}},
		{"parent of two children in one class", parent, false, []string{"3B"}},
		{"treasurer who is also a parent", both, true, []string{"1A", "3B"}},
		{"parent of a child awaiting approval", alone, false, []string{}},
	}
	for _, tt := range tests {
		it := byID[tt.id]
		if it.IsTreasurer != tt.isTreasurer || !slices.Equal(it.Classes, tt.classes) {
			t.Errorf("%s: treasurer %v classes %v, want %v %v", tt.name, it.IsTreasurer, it.Classes, tt.isTreasurer, tt.classes)
		}
	}
}

func TestBlockUser(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)
	before := time.Now().Add(-time.Second)

	got, err := repo.BlockUser(t.Context(), user, adminID, "Suspicious payouts")
	if err != nil {
		t.Fatalf("BlockUser: %v", err)
	}
	if got.ID == 0 || got.UserID != user || got.BlockedByID != adminID || got.Reason != "Suspicious payouts" || got.BlockedAt.Before(before) || got.UnblockedAt != nil {
		t.Fatalf("BlockUser = %+v, want an active block of user %d by admin %d", got, user, adminID)
	}
	if blocked, err := repo.IsBlocked(t.Context(), user); err != nil || !blocked {
		t.Fatalf("IsBlocked = %v, %v, want true", blocked, err)
	}
}

func TestBlockUserErrors(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)
	block(t, repo, user, adminID)

	tests := []struct {
		name   string
		userID int64
		want   error
	}{
		{"already blocked", user, admin.ErrAlreadyBlocked},
		{"admin", adminID, admin.ErrUserIsAdmin},
		{"missing user", 9999, gorm.ErrRecordNotFound},
	}
	for _, tt := range tests {
		if _, err := repo.BlockUser(t.Context(), tt.userID, adminID, "Reason"); !errors.Is(err, tt.want) {
			t.Errorf("BlockUser %s error = %v, want %v", tt.name, err, tt.want)
		}
	}
	if blocked, err := repo.IsBlocked(t.Context(), adminID); err != nil || blocked {
		t.Fatalf("IsBlocked(admin) = %v, %v, want false", blocked, err)
	}
}

func TestUnblockUserKeepsTheHistory(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)
	block(t, repo, user, adminID)
	before := time.Now().Add(-time.Second)

	got, err := repo.UnblockUser(t.Context(), user, adminID, "Invoices added")
	if err != nil {
		t.Fatalf("UnblockUser: %v", err)
	}
	if got.Reason != "Reason" || got.UnblockReason == nil || *got.UnblockReason != "Invoices added" ||
		got.UnblockedByID == nil || *got.UnblockedByID != adminID || got.UnblockedAt == nil || got.UnblockedAt.Before(before) {
		t.Fatalf("UnblockUser = %+v, want the block closed by admin %d with its reason", got, adminID)
	}
	if blocked, err := repo.IsBlocked(t.Context(), user); err != nil || blocked {
		t.Fatalf("IsBlocked = %v, %v, want false", blocked, err)
	}
	var stored model.UserBlock
	if err := db.First(&stored, got.ID).Error; err != nil || stored.UnblockReason == nil || *stored.UnblockReason != "Invoices added" {
		t.Fatalf("stored block = %+v, %v, want the unblock reason saved", stored, err)
	}
}

func TestUnblockUserErrors(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)

	if _, err := repo.UnblockUser(t.Context(), user, adminID, "Reason"); !errors.Is(err, admin.ErrNotBlocked) {
		t.Errorf("UnblockUser of an active user error = %v, want %v", err, admin.ErrNotBlocked)
	}
	if _, err := repo.UnblockUser(t.Context(), 9999, adminID, "Reason"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("UnblockUser of a missing user error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestUserCanBeBlockedAgainAfterUnblocking(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)
	block(t, repo, user, adminID)
	if _, err := repo.UnblockUser(t.Context(), user, adminID, "Reason"); err != nil {
		t.Fatalf("UnblockUser: %v", err)
	}

	block(t, repo, user, adminID)
	var n int64
	if err := db.Model(&model.UserBlock{}).Where("user_id = ?", user).Count(&n).Error; err != nil || n != 2 {
		t.Fatalf("blocks of the user = %d, %v, want 2", n, err)
	}
}

func block(t *testing.T, repo admin.AdminRepository, userID, adminID int64) {
	t.Helper()
	if _, err := repo.BlockUser(t.Context(), userID, adminID, "Reason"); err != nil {
		t.Fatalf("BlockUser: %v", err)
	}
}

func ids(l *admin.UserList) [2]int64 {
	var out [2]int64
	for i, it := range l.Items {
		if i < len(out) {
			out[i] = it.User.ID
		}
	}
	return out
}

func createUser(t *testing.T, db *gorm.DB, first, last, email string) int64 {
	t.Helper()
	u := model.User{FirstName: first, LastName: last, Email: email, PasswordHash: "hash"}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u.ID
}

func createAdmin(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	u := model.User{FirstName: "Admin", LastName: "Admin", Email: "admin@example.com", PasswordHash: "hash", Role: model.RoleAdmin}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("create admin: %v", err)
	}
	return u.ID
}

func setCreatedAt(t *testing.T, db *gorm.DB, userID int64, at time.Time) {
	t.Helper()
	if err := db.Model(&model.User{}).Where("id = ?", userID).Update("created_at", at).Error; err != nil {
		t.Fatalf("set created_at: %v", err)
	}
}

func createClass(t *testing.T, repo class.ClassRepository, treasurer int64, name string, requiresApproval bool) int64 {
	t.Helper()
	c, err := repo.Create(t.Context(), treasurer, model.Class{Name: name, School: "SP 12", RequiresApproval: requiresApproval})
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	return c.ID
}

func accessCode(t *testing.T, db *gorm.DB, classID int64) string {
	t.Helper()
	var code string
	if err := db.Model(&model.Class{}).Where("id = ?", classID).Select("access_code").Scan(&code).Error; err != nil {
		t.Fatalf("read access code: %v", err)
	}
	return code
}

func join(t *testing.T, db *gorm.DB, repo class.ClassRepository, childID, userID, classID int64) {
	t.Helper()
	if _, err := repo.Join(t.Context(), childID, userID, accessCode(t, db, classID)); err != nil {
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

func TestGetUserOfNewcomerHasEmptyLists(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")

	got, err := admin.NewAdminRepository(db).GetUser(t.Context(), user)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.User.Email != "anna@example.com" || got.IsTreasurer || got.Classes == nil || len(got.Classes) != 0 ||
		got.Children == nil || len(got.Children) != 0 || got.Blocks == nil || len(got.Blocks) != 0 {
		t.Fatalf("GetUser = %+v, want the user with empty non-nil lists", got)
	}
}

func TestGetUserClassesAndChildren(t *testing.T) {
	db := dbtest.DB(t)
	classes := class.NewClassRepository(db)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	other := createUser(t, db, "Piotr", "Kowalski", "piotr@example.com")
	own3B := createClass(t, classes, user, "3B", false)
	other1A := createClass(t, classes, other, "1A", false)
	waiting2C := createClass(t, classes, other, "2C", true)
	inOwn := createChild(t, db, user)
	inOther := createChild(t, db, user, other)
	waiting := createChild(t, db, user)
	free := createChild(t, db, user)
	notTheirs := createChild(t, db, other)
	join(t, db, classes, inOwn, user, own3B)
	join(t, db, classes, inOther, user, other1A)
	join(t, db, classes, waiting, user, waiting2C)
	join(t, db, classes, notTheirs, other, own3B)

	got, err := admin.NewAdminRepository(db).GetUser(t.Context(), user)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}

	wantClasses := []admin.UserClass{{ID: other1A, Name: "1A", School: "SP 12", IsTreasurer: false}, {ID: own3B, Name: "3B", School: "SP 12", IsTreasurer: true}}
	if !got.IsTreasurer || !slices.Equal(got.Classes, wantClasses) {
		t.Fatalf("treasurer %v classes %+v, want true %+v", got.IsTreasurer, got.Classes, wantClasses)
	}
	type childView struct {
		id     int64
		class  string
		status model.MembershipStatus
	}
	var children []childView
	for _, c := range got.Children {
		v := childView{id: c.ID}
		if c.Membership != nil {
			v.class, v.status = c.Membership.Class.Name, c.Membership.Status()
		}
		children = append(children, v)
	}
	want := []childView{
		{inOwn, "3B", model.MembershipStatusActive},
		{inOther, "1A", model.MembershipStatusActive},
		{waiting, "2C", model.MembershipStatusPending},
		{free, "", ""},
	}
	slices.SortFunc(children, func(a, b childView) int { return int(a.id - b.id) })
	if !slices.Equal(children, want) {
		t.Fatalf("children = %+v, want %+v", children, want)
	}
}

func TestGetUserBlockHistoryNewestFirst(t *testing.T) {
	db := dbtest.DB(t)
	user := createUser(t, db, "Anna", "Kowalska", "anna@example.com")
	first := createAdmin(t, db)
	second := createUserWithRole(t, db, "Second", "Admin", "second@example.com", model.RoleAdmin)
	repo := admin.NewAdminRepository(db)
	if _, err := repo.BlockUser(t.Context(), user, first, "Missing invoices"); err != nil {
		t.Fatalf("BlockUser: %v", err)
	}
	if _, err := repo.UnblockUser(t.Context(), user, second, "Invoices added"); err != nil {
		t.Fatalf("UnblockUser: %v", err)
	}
	if _, err := repo.BlockUser(t.Context(), user, second, "Again"); err != nil {
		t.Fatalf("BlockUser again: %v", err)
	}

	got, err := repo.GetUser(t.Context(), user)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if len(got.Blocks) != 2 {
		t.Fatalf("Blocks = %+v, want 2", got.Blocks)
	}
	latest, older := got.Blocks[0], got.Blocks[1]
	if latest.Reason != "Again" || latest.UnblockedAt != nil || latest.UnblockedBy != nil || latest.BlockedBy.FirstName != "Second" {
		t.Errorf("latest block = %+v, want the active block by Second", latest)
	}
	if older.Reason != "Missing invoices" || older.BlockedBy.FirstName != "Admin" || older.UnblockedAt == nil ||
		older.UnblockReason == nil || *older.UnblockReason != "Invoices added" || older.UnblockedBy == nil || older.UnblockedBy.FirstName != "Second" {
		t.Errorf("older block = %+v, want the closed block by Admin lifted by Second", older)
	}
}

func TestGetUserOfAdminOrMissingUser(t *testing.T) {
	db := dbtest.DB(t)
	adminID := createAdmin(t, db)
	repo := admin.NewAdminRepository(db)

	for name, id := range map[string]int64{"admin": adminID, "missing user": 9999} {
		if _, err := repo.GetUser(t.Context(), id); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("GetUser of %s error = %v, want %v", name, err, gorm.ErrRecordNotFound)
		}
	}
}

func createUserWithRole(t *testing.T, db *gorm.DB, first, last, email string, role model.Role) int64 {
	t.Helper()
	u := model.User{FirstName: first, LastName: last, Email: email, PasswordHash: "hash", Role: role}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u.ID
}
