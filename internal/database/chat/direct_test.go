package chat_test

import (
	"errors"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/database/child"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type school struct {
	db                                                                 *gorm.DB
	repo                                                               chat.ChatRepository
	admin, treasurer3B, parent3B, otherParent3B, treasurer4A, parent4A int64
	class3B, class4A                                                   int64
}

func newSchool(t *testing.T) school {
	t.Helper()
	db := dbtest.DB(t)
	s := school{db: db, repo: chat.NewChatRepository(db)}
	person := func(first, last string) int64 {
		u, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{FirstName: first, LastName: last, Email: first + "@example.com", PasswordHash: "hash"})
		if err != nil {
			t.Fatalf("create %s: %v", first, err)
		}
		return u.ID
	}
	s.admin = person("Alan", "Admin")
	s.treasurer3B = person("Grace", "Harper")
	s.parent3B = person("Oliver", "Nash")
	s.otherParent3B = person("Mark", "Young")
	s.treasurer4A = person("Emma", "Lewis")
	s.parent4A = person("Sophie", "Moore")
	if err := db.Model(&model.User{}).Where("id = ?", s.admin).Update("role", model.RoleAdmin).Error; err != nil {
		t.Fatal(err)
	}
	classes := class.NewClassRepository(db)
	newClass := func(treasurer int64, name, school string) *model.Class {
		c, err := classes.Create(t.Context(), treasurer, model.Class{Name: name, School: school})
		if err != nil {
			t.Fatalf("create class: %v", err)
		}
		return c
	}
	c3B, c4A := newClass(s.treasurer3B, "3B", "Maple Primary School"), newClass(s.treasurer4A, "4A", "Oak Primary School")
	s.class3B, s.class4A = c3B.ID, c4A.ID
	join := func(parent int64, name string, c *model.Class) {
		ch, err := child.NewChildRepository(db).Create(t.Context(), parent, model.Child{FirstName: name, LastName: "Test", BirthDate: time.Now().AddDate(-8, 0, 0)})
		if err != nil {
			t.Fatalf("create child: %v", err)
		}
		if _, err := classes.Join(t.Context(), ch.ID, parent, c.AccessCode); err != nil {
			t.Fatalf("join: %v", err)
		}
	}
	join(s.parent3B, "Lily", c3B)
	join(s.otherParent3B, "Amy", c3B)
	join(s.parent4A, "Jack", c4A)
	return s
}

func ids(candidates []chat.Candidate) []int64 {
	out := make([]int64, len(candidates))
	for i, c := range candidates {
		out[i] = c.User.ID
	}
	return out
}

func TestCandidates(t *testing.T) {
	s := newSchool(t)
	for _, tt := range []struct {
		name  string
		user  int64
		query string
		want  []int64
	}{
		// ordered by last name
		{"parent sees admin, treasurer and parents of own class", s.parent3B, "", []int64{s.admin, s.treasurer3B, s.otherParent3B}},
		{"treasurer sees admin and parents of own class", s.treasurer3B, "", []int64{s.admin, s.parent3B, s.otherParent3B}},
		{"admin sees treasurers only", s.admin, "", []int64{s.treasurer3B, s.treasurer4A}},
		{"search by name", s.parent3B, "harp", []int64{s.treasurer3B}},
		{"search by full name", s.parent3B, "mark young", []int64{s.otherParent3B}},
		{"search by class", s.parent3B, "3b", []int64{s.treasurer3B, s.otherParent3B}},
		{"search by school", s.admin, "oak", []int64{s.treasurer4A}},
		{"search finds nobody", s.parent3B, "sophie", nil},
		{"search with wildcard characters is literal", s.parent3B, "%", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.repo.Candidates(t.Context(), tt.user, tt.query)
			if err != nil {
				t.Fatalf("Candidates: %v", err)
			}
			if !equal(ids(got), tt.want) {
				t.Fatalf("Candidates = %v, want %v", ids(got), tt.want)
			}
		})
	}
}

func TestCandidateContext(t *testing.T) {
	s := newSchool(t)
	got, err := s.repo.Candidates(t.Context(), s.parent3B, "")
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	byUser := map[int64]chat.Context{}
	for _, c := range got {
		byUser[c.User.ID] = c.Context
	}
	if c := byUser[s.admin]; c.Role != chat.RoleAdmin || c.ClassID != nil {
		t.Errorf("admin context = %+v", c)
	}
	if c := byUser[s.treasurer3B]; c.Role != chat.RoleTreasurer || c.ClassName != "3B" || c.School != "Maple Primary School" || c.ChildName != "" {
		t.Errorf("treasurer context = %+v", c)
	}
	if c := byUser[s.otherParent3B]; c.Role != chat.RoleParent || c.ClassName != "3B" || c.ChildName != "Amy" || *c.ClassID != s.class3B {
		t.Errorf("parent context = %+v", c)
	}
}

func TestPendingParentIsNotReachable(t *testing.T) {
	s := newSchool(t)
	db := s.db
	pendingParent, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{FirstName: "Henry", LastName: "Hall", Email: "henry@example.com", PasswordHash: "hash"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := child.NewChildRepository(db).Create(t.Context(), pendingParent.ID, model.Child{FirstName: "Ella", LastName: "Test", BirthDate: time.Now().AddDate(-8, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE classes SET requires_approval = true WHERE id = ?", s.class3B).Error; err != nil {
		t.Fatal(err)
	}
	var code string
	if err := db.Raw("SELECT access_code FROM classes WHERE id = ?", s.class3B).Scan(&code).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := class.NewClassRepository(db).Join(t.Context(), ch.ID, pendingParent.ID, code); err != nil {
		t.Fatalf("join: %v", err)
	}

	got, err := s.repo.Candidates(t.Context(), s.parent3B, "")
	if err != nil || !equal(ids(got), []int64{s.admin, s.treasurer3B, s.otherParent3B}) {
		t.Fatalf("Candidates = %v, %v, want the pending parent left out", ids(got), err)
	}
	if ok, err := s.repo.CanStartDirect(t.Context(), s.parent3B, pendingParent.ID); err != nil || ok {
		t.Fatalf("CanStartDirect to a pending parent = %v, %v, want false", ok, err)
	}
}

func TestCanStartDirect(t *testing.T) {
	s := newSchool(t)
	for _, tt := range []struct {
		name        string
		user, other int64
		want        bool
	}{
		{"parent to treasurer", s.parent3B, s.treasurer3B, true},
		{"treasurer to parent", s.treasurer3B, s.parent3B, true},
		{"parent to parent of the same class", s.parent3B, s.otherParent3B, true},
		{"parent to admin", s.parent3B, s.admin, true},
		{"treasurer to admin", s.treasurer3B, s.admin, true},
		{"admin to treasurer", s.admin, s.treasurer3B, true},
		{"admin to parent", s.admin, s.parent3B, false},
		{"parent to parent of another class", s.parent3B, s.parent4A, false},
		{"parent to treasurer of another class", s.parent3B, s.treasurer4A, false},
		{"treasurer to treasurer", s.treasurer3B, s.treasurer4A, false},
		{"to yourself", s.parent3B, s.parent3B, false},
		{"to nobody", s.parent3B, 999, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.repo.CanStartDirect(t.Context(), tt.user, tt.other)
			if err != nil || got != tt.want {
				t.Fatalf("CanStartDirect(%d, %d) = %v, %v, want %v", tt.user, tt.other, got, err, tt.want)
			}
		})
	}
}

func TestDescribeUsers(t *testing.T) {
	s := newSchool(t)
	got, err := s.repo.DescribeUsers(t.Context(), []int64{s.admin, s.treasurer3B, s.parent4A, 999})
	if err != nil {
		t.Fatalf("DescribeUsers: %v", err)
	}
	if got[s.admin].Role != chat.RoleAdmin || got[s.treasurer3B].Role != chat.RoleTreasurer || got[s.treasurer3B].ClassName != "3B" {
		t.Errorf("admin and treasurer = %+v, %+v", got[s.admin], got[s.treasurer3B])
	}
	if c := got[s.parent4A]; c.Role != chat.RoleParent || c.ClassName != "4A" || c.ChildName != "Jack" {
		t.Errorf("parent = %+v", c)
	}
	if _, ok := got[999]; ok || len(got) != 3 {
		t.Errorf("described = %+v, want the three known users", got)
	}
	if empty, err := s.repo.DescribeUsers(t.Context(), nil); err != nil || len(empty) != 0 {
		t.Errorf("DescribeUsers(nil) = %v, %v", empty, err)
	}
}

func equal(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s school) say(t *testing.T, conversationID, sender int64, body string) {
	t.Helper()
	if _, err := s.repo.CreateMessage(t.Context(), conversationID, sender, body); err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
}

func (s school) direct(t *testing.T, a, b int64) int64 {
	t.Helper()
	c, err := s.repo.DirectConversation(t.Context(), a, b)
	if err != nil {
		t.Fatalf("DirectConversation: %v", err)
	}
	return c.ID
}

func TestListDirect(t *testing.T) {
	s := newSchool(t)
	withTreasurer, withOtherParent, withAdmin := s.direct(t, s.parent3B, s.treasurer3B), s.direct(t, s.parent3B, s.otherParent3B), s.direct(t, s.parent3B, s.admin)
	s.direct(t, s.treasurer3B, s.otherParent3B)
	s.say(t, withTreasurer, s.treasurer3B, "first")
	s.say(t, withOtherParent, s.otherParent3B, "hi")
	s.say(t, withTreasurer, s.treasurer3B, "second")
	s.say(t, withTreasurer, s.parent3B, "reply")

	got, err := s.repo.ListDirect(t.Context(), s.parent3B, "")
	if err != nil {
		t.Fatalf("ListDirect: %v", err)
	}
	var order []int64
	for _, d := range got {
		order = append(order, d.ID)
	}
	if !equal(order, []int64{withTreasurer, withOtherParent, withAdmin}) {
		t.Fatalf("conversations = %v, want newest message first and the empty one last: %v", order, []int64{withTreasurer, withOtherParent, withAdmin})
	}
	if got[0].Other.ID != s.treasurer3B || got[0].Last == nil || got[0].Last.Body != "reply" || got[0].Unread != 2 {
		t.Errorf("first = other %d, last %+v, unread %d, want the treasurer, \"reply\", 2 unread", got[0].Other.ID, got[0].Last, got[0].Unread)
	}
	if got[1].Other.ID != s.otherParent3B || got[1].Unread != 1 {
		t.Errorf("second = other %d, unread %d, want the other parent, 1", got[1].Other.ID, got[1].Unread)
	}
	if got[2].Other.ID != s.admin || got[2].Last != nil || got[2].Unread != 0 {
		t.Errorf("third = other %d, last %+v, unread %d, want the empty one with the admin", got[2].Other.ID, got[2].Last, got[2].Unread)
	}

	if err := s.repo.MarkRead(t.Context(), withTreasurer, s.parent3B); err != nil {
		t.Fatal(err)
	}
	got, _ = s.repo.ListDirect(t.Context(), s.parent3B, "")
	if got[0].Unread != 0 {
		t.Errorf("unread after reading = %d, want 0", got[0].Unread)
	}

	for query, want := range map[string][]int64{
		"harp":       {withTreasurer},
		"GRACE":      {withTreasurer},
		"young mark": {withOtherParent},
		"mark young": {withOtherParent},
		"sophie":     nil,
		"%":          nil,
	} {
		got, err := s.repo.ListDirect(t.Context(), s.parent3B, query)
		if err != nil {
			t.Fatalf("ListDirect(%q): %v", query, err)
		}
		var ids []int64
		for _, d := range got {
			ids = append(ids, d.ID)
		}
		if !equal(ids, want) {
			t.Errorf("ListDirect(%q) = %v, want %v", query, ids, want)
		}
	}
}

func TestListDirectOfNewUserIsEmpty(t *testing.T) {
	s := newSchool(t)
	got, err := s.repo.ListDirect(t.Context(), s.parent4A, "")
	if err != nil || len(got) != 0 {
		t.Fatalf("ListDirect = %v, %v, want nothing", got, err)
	}
}

func TestGetAndFindDirect(t *testing.T) {
	s := newSchool(t)
	id := s.direct(t, s.parent3B, s.treasurer3B)

	for _, me := range []int64{s.parent3B, s.treasurer3B} {
		got, err := s.repo.GetDirect(t.Context(), id, me)
		if err != nil || got.ID != id {
			t.Fatalf("GetDirect(user %d) = %+v, %v", me, got, err)
		}
		if want := s.parent3B + s.treasurer3B - me; got.Other.ID != want {
			t.Errorf("GetDirect(user %d) other = %d, want %d", me, got.Other.ID, want)
		}
	}
	if _, err := s.repo.GetDirect(t.Context(), id, s.otherParent3B); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirect by a stranger: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
	classChat, err := s.repo.ClassConversation(t.Context(), s.class3B)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.GetDirect(t.Context(), classChat.ID, s.parent3B); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirect of a class chat: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}

	if found, err := s.repo.FindDirect(t.Context(), s.treasurer3B, s.parent3B); err != nil || found.ID != id {
		t.Errorf("FindDirect = %+v, %v, want conversation %d", found, err, id)
	}
	if _, err := s.repo.FindDirect(t.Context(), s.parent3B, s.otherParent3B); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("FindDirect without a conversation: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestTotalUnread(t *testing.T) {
	s := newSchool(t)
	classChat, err := s.repo.ClassConversation(t.Context(), s.class3B)
	if err != nil {
		t.Fatal(err)
	}
	otherClassChat, err := s.repo.ClassConversation(t.Context(), s.class4A)
	if err != nil {
		t.Fatal(err)
	}
	direct, other := s.direct(t, s.parent3B, s.treasurer3B), s.direct(t, s.otherParent3B, s.treasurer3B)

	s.say(t, classChat.ID, s.treasurer3B, "to the class")
	s.say(t, classChat.ID, s.parent3B, "my own message")
	s.say(t, otherClassChat.ID, s.treasurer4A, "another class")
	s.say(t, direct, s.treasurer3B, "just you")
	s.say(t, other, s.otherParent3B, "not for the parent")

	total := func(user int64) int64 {
		t.Helper()
		n, err := s.repo.TotalUnread(t.Context(), user)
		if err != nil {
			t.Fatalf("TotalUnread: %v", err)
		}
		return n
	}
	if got := total(s.parent3B); got != 2 {
		t.Errorf("parent unread = %d, want 2 (class message and direct message)", got)
	}
	if got := total(s.otherParent3B); got != 2 {
		t.Errorf("other parent unread = %d, want 2 (treasurer and parent in the class chat)", got)
	}
	if got := total(s.parent4A); got != 1 {
		t.Errorf("parent of 4A unread = %d, want 1 (class 4A chat)", got)
	}
	if got := total(s.admin); got != 0 {
		t.Errorf("Admin unread = %d, want 0", got)
	}

	if err := s.repo.MarkRead(t.Context(), direct, s.parent3B); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.MarkRead(t.Context(), classChat.ID, s.parent3B); err != nil {
		t.Fatal(err)
	}
	if got := total(s.parent3B); got != 0 {
		t.Errorf("parent unread after reading = %d, want 0", got)
	}
}
