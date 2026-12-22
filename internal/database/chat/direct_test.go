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

// school has two classes. 3B: treasurer Anna, parents Piotr (child Ola) and Marek (child Ala, still waiting for approval
// in the "pending" case). 4A: treasurer Ewa, parent Zofia. Admin is Adam.
type school struct {
	db                                   *gorm.DB
	repo                                 chat.ChatRepository
	adam, anna, piotr, marek, ewa, zofia int64
	class3B, class4A                     int64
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
	s.adam, s.anna, s.piotr, s.marek, s.ewa, s.zofia = person("Adam", "Admin"), person("Anna", "Kowalska"), person("Piotr", "Nowak"), person("Marek", "Zielinski"), person("Ewa", "Lis"), person("Zofia", "Mazur")
	if err := db.Model(&model.User{}).Where("id = ?", s.adam).Update("role", model.RoleAdmin).Error; err != nil {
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
	c3B, c4A := newClass(s.anna, "3B", "SP 12 Lodz"), newClass(s.ewa, "4A", "SP 3 Warsaw")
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
	join(s.piotr, "Ola", c3B)
	join(s.marek, "Ala", c3B)
	join(s.zofia, "Jan", c4A)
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
		{"parent sees admin, treasurer and parents of own class", s.piotr, "", []int64{s.adam, s.anna, s.marek}},
		{"treasurer sees admin and parents of own class", s.anna, "", []int64{s.adam, s.piotr, s.marek}},
		{"admin sees treasurers only", s.adam, "", []int64{s.anna, s.ewa}},
		{"search by name", s.piotr, "kowal", []int64{s.anna}},
		{"search by full name", s.piotr, "marek zielinski", []int64{s.marek}},
		{"search by class", s.piotr, "3b", []int64{s.anna, s.marek}},
		{"search by school", s.adam, "warsaw", []int64{s.ewa}},
		{"search finds nobody", s.piotr, "zofia", nil},
		{"search with wildcard characters is literal", s.piotr, "%", nil},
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
	got, err := s.repo.Candidates(t.Context(), s.piotr, "")
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	byUser := map[int64]chat.Context{}
	for _, c := range got {
		byUser[c.User.ID] = c.Context
	}
	if c := byUser[s.adam]; c.Role != chat.RoleAdmin || c.ClassID != nil {
		t.Errorf("admin context = %+v", c)
	}
	if c := byUser[s.anna]; c.Role != chat.RoleTreasurer || c.ClassName != "3B" || c.School != "SP 12 Lodz" || c.ChildName != "" {
		t.Errorf("treasurer context = %+v", c)
	}
	if c := byUser[s.marek]; c.Role != chat.RoleParent || c.ClassName != "3B" || c.ChildName != "Ala" || *c.ClassID != s.class3B {
		t.Errorf("parent context = %+v", c)
	}
}

func TestPendingParentIsNotReachable(t *testing.T) {
	s := newSchool(t)
	db := s.db
	hanna, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{FirstName: "Hanna", LastName: "Pending", Email: "hanna@example.com", PasswordHash: "hash"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := child.NewChildRepository(db).Create(t.Context(), hanna.ID, model.Child{FirstName: "Ela", LastName: "Test", BirthDate: time.Now().AddDate(-8, 0, 0)})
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
	if _, err := class.NewClassRepository(db).Join(t.Context(), ch.ID, hanna.ID, code); err != nil {
		t.Fatalf("join: %v", err)
	}

	got, err := s.repo.Candidates(t.Context(), s.piotr, "")
	if err != nil || !equal(ids(got), []int64{s.adam, s.anna, s.marek}) {
		t.Fatalf("Candidates = %v, %v, want the pending parent left out", ids(got), err)
	}
	if ok, err := s.repo.CanStartDirect(t.Context(), s.piotr, hanna.ID); err != nil || ok {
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
		{"parent to treasurer", s.piotr, s.anna, true},
		{"treasurer to parent", s.anna, s.piotr, true},
		{"parent to parent of the same class", s.piotr, s.marek, true},
		{"parent to admin", s.piotr, s.adam, true},
		{"treasurer to admin", s.anna, s.adam, true},
		{"admin to treasurer", s.adam, s.anna, true},
		{"admin to parent", s.adam, s.piotr, false},
		{"parent to parent of another class", s.piotr, s.zofia, false},
		{"parent to treasurer of another class", s.piotr, s.ewa, false},
		{"treasurer to treasurer", s.anna, s.ewa, false},
		{"to yourself", s.piotr, s.piotr, false},
		{"to nobody", s.piotr, 999, false},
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
	got, err := s.repo.DescribeUsers(t.Context(), []int64{s.adam, s.anna, s.zofia, 999})
	if err != nil {
		t.Fatalf("DescribeUsers: %v", err)
	}
	if got[s.adam].Role != chat.RoleAdmin || got[s.anna].Role != chat.RoleTreasurer || got[s.anna].ClassName != "3B" {
		t.Errorf("admin and treasurer = %+v, %+v", got[s.adam], got[s.anna])
	}
	if c := got[s.zofia]; c.Role != chat.RoleParent || c.ClassName != "4A" || c.ChildName != "Jan" {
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
	withAnna, withMarek, withAdam := s.direct(t, s.piotr, s.anna), s.direct(t, s.piotr, s.marek), s.direct(t, s.piotr, s.adam)
	s.direct(t, s.anna, s.marek) // not Piotr's
	s.say(t, withAnna, s.anna, "first")
	s.say(t, withMarek, s.marek, "hi")
	s.say(t, withAnna, s.anna, "second")
	s.say(t, withAnna, s.piotr, "reply")

	got, err := s.repo.ListDirect(t.Context(), s.piotr, "")
	if err != nil {
		t.Fatalf("ListDirect: %v", err)
	}
	var order []int64
	for _, d := range got {
		order = append(order, d.ID)
	}
	if !equal(order, []int64{withAnna, withMarek, withAdam}) {
		t.Fatalf("conversations = %v, want newest message first and the empty one last: %v", order, []int64{withAnna, withMarek, withAdam})
	}
	if got[0].Other.ID != s.anna || got[0].Last == nil || got[0].Last.Body != "reply" || got[0].Unread != 2 {
		t.Errorf("first = other %d, last %+v, unread %d, want Anna, \"reply\", 2 unread", got[0].Other.ID, got[0].Last, got[0].Unread)
	}
	if got[1].Other.ID != s.marek || got[1].Unread != 1 {
		t.Errorf("second = other %d, unread %d, want Marek, 1", got[1].Other.ID, got[1].Unread)
	}
	if got[2].Other.ID != s.adam || got[2].Last != nil || got[2].Unread != 0 {
		t.Errorf("third = other %d, last %+v, unread %d, want the empty one with Adam", got[2].Other.ID, got[2].Last, got[2].Unread)
	}

	if err := s.repo.MarkRead(t.Context(), withAnna, s.piotr); err != nil {
		t.Fatal(err)
	}
	got, _ = s.repo.ListDirect(t.Context(), s.piotr, "")
	if got[0].Unread != 0 {
		t.Errorf("unread after reading = %d, want 0", got[0].Unread)
	}

	for query, want := range map[string][]int64{"kowal": {withAnna}, "ANNA": {withAnna}, "zielinski marek": {withMarek}, "marek zielinski": {withMarek}, "zofia": nil, "%": nil} {
		got, err := s.repo.ListDirect(t.Context(), s.piotr, query)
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
	got, err := s.repo.ListDirect(t.Context(), s.zofia, "")
	if err != nil || len(got) != 0 {
		t.Fatalf("ListDirect = %v, %v, want nothing", got, err)
	}
}

func TestGetAndFindDirect(t *testing.T) {
	s := newSchool(t)
	id := s.direct(t, s.piotr, s.anna)

	for _, me := range []int64{s.piotr, s.anna} {
		got, err := s.repo.GetDirect(t.Context(), id, me)
		if err != nil || got.ID != id {
			t.Fatalf("GetDirect(user %d) = %+v, %v", me, got, err)
		}
		if want := s.piotr + s.anna - me; got.Other.ID != want {
			t.Errorf("GetDirect(user %d) other = %d, want %d", me, got.Other.ID, want)
		}
	}
	if _, err := s.repo.GetDirect(t.Context(), id, s.marek); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirect by a stranger: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
	classChat, err := s.repo.ClassConversation(t.Context(), s.class3B)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.GetDirect(t.Context(), classChat.ID, s.piotr); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirect of a class chat: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}

	if found, err := s.repo.FindDirect(t.Context(), s.anna, s.piotr); err != nil || found.ID != id {
		t.Errorf("FindDirect = %+v, %v, want conversation %d", found, err, id)
	}
	if _, err := s.repo.FindDirect(t.Context(), s.piotr, s.marek); !errors.Is(err, gorm.ErrRecordNotFound) {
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
	direct, other := s.direct(t, s.piotr, s.anna), s.direct(t, s.marek, s.anna)

	s.say(t, classChat.ID, s.anna, "to the class")
	s.say(t, classChat.ID, s.piotr, "my own message")
	s.say(t, otherClassChat.ID, s.ewa, "another class")
	s.say(t, direct, s.anna, "just you")
	s.say(t, other, s.marek, "not for Piotr")

	total := func(user int64) int64 {
		t.Helper()
		n, err := s.repo.TotalUnread(t.Context(), user)
		if err != nil {
			t.Fatalf("TotalUnread: %v", err)
		}
		return n
	}
	if got := total(s.piotr); got != 2 {
		t.Errorf("Piotr unread = %d, want 2 (class message and direct message)", got)
	}
	if got := total(s.marek); got != 2 {
		t.Errorf("Marek unread = %d, want 2 (Anna and Piotr in the class chat)", got)
	}
	if got := total(s.zofia); got != 1 {
		t.Errorf("Zofia unread = %d, want 1 (class 4A chat)", got)
	}
	if got := total(s.adam); got != 0 {
		t.Errorf("Admin unread = %d, want 0", got)
	}

	if err := s.repo.MarkRead(t.Context(), direct, s.piotr); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.MarkRead(t.Context(), classChat.ID, s.piotr); err != nil {
		t.Fatal(err)
	}
	if got := total(s.piotr); got != 0 {
		t.Errorf("Piotr unread after reading = %d, want 0", got)
	}
}
