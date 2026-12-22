package chat_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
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

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestClassConversationIsCreatedOnce(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	treasurer := newUser(t, db, "treasurer@example.com")
	class3B, class4A := newClass(t, db, treasurer, "3B"), newClass(t, db, treasurer, "4A")

	first, err := repo.ClassConversation(t.Context(), class3B)
	if err != nil {
		t.Fatalf("ClassConversation: %v", err)
	}
	if first.Kind != model.ConversationKindClass || first.ClassID == nil || *first.ClassID != class3B {
		t.Fatalf("ClassConversation = %+v, want the class conversation of class %d", first, class3B)
	}
	again, err := repo.ClassConversation(t.Context(), class3B)
	if err != nil || again.ID != first.ID {
		t.Fatalf("second ClassConversation = %+v, %v, want conversation %d again", again, err, first.ID)
	}
	other, err := repo.ClassConversation(t.Context(), class4A)
	if err != nil || other.ID == first.ID {
		t.Fatalf("ClassConversation of another class = %+v, %v, want a different conversation", other, err)
	}
}

func TestDirectConversationIsOnePerPair(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	alice, bob, carol := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com"), newUser(t, db, "carol@example.com")

	first, err := repo.DirectConversation(t.Context(), bob, alice)
	if err != nil {
		t.Fatalf("DirectConversation: %v", err)
	}
	if first.Kind != model.ConversationKindDirect || *first.UserLowID != min(alice, bob) || *first.UserHighID != max(alice, bob) {
		t.Fatalf("DirectConversation = %+v, want the users stored lowest ID first", first)
	}
	reversed, err := repo.DirectConversation(t.Context(), alice, bob)
	if err != nil || reversed.ID != first.ID {
		t.Fatalf("DirectConversation in the other order = %+v, %v, want conversation %d", reversed, err, first.ID)
	}
	other, err := repo.DirectConversation(t.Context(), alice, carol)
	if err != nil || other.ID == first.ID {
		t.Fatalf("DirectConversation with someone else = %+v, %v, want a different conversation", other, err)
	}
	if _, err := repo.DirectConversation(t.Context(), alice, alice); err == nil {
		t.Fatal("DirectConversation with yourself succeeded")
	}
}

func TestGetConversationNotFound(t *testing.T) {
	_, err := chat.NewChatRepository(dbtest.DB(t)).GetConversation(t.Context(), 999)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("GetConversation error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestListMessagesPaging(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	alice, bob := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com")
	conversation, err := repo.DirectConversation(t.Context(), alice, bob)
	if err != nil {
		t.Fatalf("DirectConversation: %v", err)
	}
	ids := make([]int64, 0, 5)
	for i := 1; i <= 5; i++ {
		sender := alice
		if i%2 == 0 {
			sender = bob
		}
		m, err := repo.CreateMessage(t.Context(), conversation.ID, sender, fmt.Sprintf("message %d", i))
		if err != nil {
			t.Fatalf("CreateMessage: %v", err)
		}
		ids = append(ids, m.ID)
	}

	for _, tt := range []struct {
		name string
		page chat.MessagePage
		want []int64
	}{
		{"latest", chat.MessagePage{Limit: 2}, ids[3:5]},
		{"everything", chat.MessagePage{Limit: 50}, ids},
		{"older than a message", chat.MessagePage{Limit: 2, Before: ids[3]}, ids[1:3]},
		{"older than the first", chat.MessagePage{Limit: 2, Before: ids[0]}, nil},
		{"newer than a message", chat.MessagePage{Limit: 2, After: ids[1]}, ids[2:4]},
		{"newer than the last", chat.MessagePage{Limit: 2, After: ids[4]}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.ListMessages(t.Context(), conversation.ID, tt.page)
			if err != nil {
				t.Fatalf("ListMessages: %v", err)
			}
			var gotIDs []int64
			for _, m := range got {
				gotIDs = append(gotIDs, m.ID)
				if m.Sender.ID != m.SenderID || m.Sender.FirstName == "" {
					t.Errorf("message %d has no sender loaded: %+v", m.ID, m.Sender)
				}
			}
			if !slices.Equal(gotIDs, tt.want) {
				t.Fatalf("ListMessages = %v, want %v", gotIDs, tt.want)
			}
		})
	}

	other, err := repo.DirectConversation(t.Context(), alice, newUser(t, db, "carol@example.com"))
	if err != nil {
		t.Fatalf("DirectConversation: %v", err)
	}
	if got, err := repo.ListMessages(t.Context(), other.ID, chat.MessagePage{Limit: 50}); err != nil || len(got) != 0 {
		t.Fatalf("ListMessages of another conversation = %v, %v, want nothing", got, err)
	}
}

func TestCreateMessageRejectsBlankBody(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	alice, bob := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com")
	conversation, err := repo.DirectConversation(t.Context(), alice, bob)
	if err != nil {
		t.Fatalf("DirectConversation: %v", err)
	}
	for _, body := range []string{"", "   ", "\n\t "} {
		if _, err := repo.CreateMessage(t.Context(), conversation.ID, alice, body); err == nil {
			t.Errorf("CreateMessage(%q) succeeded, want an error", body)
		}
	}
}

func TestUnreadAndMarkRead(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	alice, bob := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com")
	conversation, err := repo.DirectConversation(t.Context(), alice, bob)
	if err != nil {
		t.Fatalf("DirectConversation: %v", err)
	}
	send := func(sender int64) {
		t.Helper()
		if _, err := repo.CreateMessage(t.Context(), conversation.ID, sender, "hello"); err != nil {
			t.Fatalf("CreateMessage: %v", err)
		}
	}
	assertUnread := func(userID int64, want int64) {
		t.Helper()
		got, err := repo.Unread(t.Context(), conversation.ID, userID)
		if err != nil || got != want {
			t.Fatalf("Unread(user %d) = %d, %v, want %d", userID, got, err, want)
		}
	}

	assertUnread(bob, 0)
	if err := repo.MarkRead(t.Context(), conversation.ID, bob); err != nil {
		t.Fatalf("MarkRead of an empty conversation: %v", err)
	}
	send(alice)
	send(alice)
	send(bob)
	assertUnread(bob, 2)
	assertUnread(alice, 1)

	if err := repo.MarkRead(t.Context(), conversation.ID, bob); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	assertUnread(bob, 0)
	assertUnread(alice, 1)

	send(alice)
	assertUnread(bob, 1)
	for range 2 {
		if err := repo.MarkRead(t.Context(), conversation.ID, bob); err != nil {
			t.Fatalf("MarkRead again: %v", err)
		}
	}
	assertUnread(bob, 0)
}

func newUser(t *testing.T, db *gorm.DB, email string) int64 {
	t.Helper()
	u, err := user.NewUserRepository(db).Create(t.Context(), user.CreateUserParams{FirstName: "Test", LastName: "User", Email: email, PasswordHash: "hash"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u.ID
}

func newClass(t *testing.T, db *gorm.DB, treasurerID int64, name string) int64 {
	t.Helper()
	c, err := class.NewClassRepository(db).Create(t.Context(), treasurerID, model.Class{Name: name, School: "Maple Primary School"})
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	return c.ID
}

func TestClassChatAccess(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	classes := class.NewClassRepository(db)
	treasurer, parent, pending, stranger := newUser(t, db, "t@example.com"), newUser(t, db, "p@example.com"), newUser(t, db, "q@example.com"), newUser(t, db, "s@example.com")
	other := newUser(t, db, "o@example.com")
	created, err := classes.Create(t.Context(), treasurer, model.Class{Name: "3B", School: "Maple Primary School"})
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	classID, code := created.ID, created.AccessCode

	joined := newChild(t, db, parent, "Lily")
	if _, err := classes.Join(t.Context(), joined, parent, code); err != nil {
		t.Fatalf("join: %v", err)
	}
	// a second parent of the same child must not be counted twice
	if err := child.NewChildRepository(db).AddParent(t.Context(), joined, other); err != nil {
		t.Fatalf("add parent: %v", err)
	}
	requested := newChild(t, db, pending, "Amy")
	if err := db.Exec("UPDATE classes SET requires_approval = true WHERE id = ?", classID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := classes.Join(t.Context(), requested, pending, code); err != nil {
		t.Fatalf("join request: %v", err)
	}

	for _, member := range []int64{treasurer, parent, other} {
		got, err := repo.ClassChat(t.Context(), classID, member)
		if err != nil {
			t.Fatalf("ClassChat(user %d): %v", member, err)
		}
		if got.Class.ID != classID || got.Class.Treasurer.ID != treasurer || got.ParentCount != 2 {
			t.Errorf("ClassChat(user %d) = class %d, treasurer %d, %d parents, want class %d, treasurer %d, 2 parents",
				member, got.Class.ID, got.Class.Treasurer.ID, got.ParentCount, classID, treasurer)
		}
	}
	for name, userID := range map[string]int64{"parent of a pending child": pending, "stranger": stranger} {
		if _, err := repo.ClassChat(t.Context(), classID, userID); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("ClassChat for %s: error = %v, want %v", name, err, gorm.ErrRecordNotFound)
		}
	}
	if _, err := repo.ClassChat(t.Context(), 999, treasurer); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("ClassChat of a missing class: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func newChild(t *testing.T, db *gorm.DB, parentID int64, name string) int64 {
	t.Helper()
	c, err := child.NewChildRepository(db).Create(t.Context(), parentID, model.Child{FirstName: name, LastName: "Test", BirthDate: time.Now().AddDate(-8, 0, 0)})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	return c.ID
}

func TestConversationIsCreatedOnceUnderConcurrency(t *testing.T) {
	db := dbtest.DB(t)
	repo := chat.NewChatRepository(db)
	treasurer, parent := newUser(t, db, "treasurer@example.com"), newUser(t, db, "parent@example.com")
	classID := newClass(t, db, treasurer, "3B")

	const callers = 10
	direct, group := make([]int64, callers), make([]int64, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			d, err := repo.DirectConversation(t.Context(), parent, treasurer)
			if err != nil {
				t.Errorf("DirectConversation: %v", err)
				return
			}
			c, err := repo.ClassConversation(t.Context(), classID)
			if err != nil {
				t.Errorf("ClassConversation: %v", err)
				return
			}
			direct[i], group[i] = d.ID, c.ID
		})
	}
	wg.Wait()
	for i := range callers {
		if direct[i] != direct[0] || group[i] != group[0] {
			t.Fatalf("callers got different conversations: direct %v, class %v", direct, group)
		}
	}
}
