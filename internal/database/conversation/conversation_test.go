package conversation_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/child"
	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestGetOrCreateClassConversationCreatesItOnce(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	treasurer := newUser(t, db, "treasurer@example.com")
	class3B, class4A := newClass(t, db, treasurer, "3B"), newClass(t, db, treasurer, "4A")

	first, err := repository.GetOrCreateClassConversation(ctx, class3B)
	if err != nil {
		t.Fatalf("GetOrCreateClassConversation: %v", err)
	}
	isClassConversation := first.Kind == model.ConversationKindClass &&
		first.ClassID != nil &&
		*first.ClassID == class3B
	if !isClassConversation {
		t.Fatalf("first call = %+v, want the conversation of class %d", first, class3B)
	}
	again, err := repository.GetOrCreateClassConversation(ctx, class3B)
	if err != nil || again.ID != first.ID {
		t.Fatalf("second call = %+v, %v, want conversation %d again", again, err, first.ID)
	}
	other, err := repository.GetOrCreateClassConversation(ctx, class4A)
	if err != nil || other.ID == first.ID {
		t.Fatalf("call for another class = %+v, %v, want a different conversation", other, err)
	}
}

func TestGetOrCreateDirectConversationIsOnePerPair(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	alice := newUser(t, db, "alice@example.com")
	bob := newUser(t, db, "bob@example.com")
	carol := newUser(t, db, "carol@example.com")

	first, err := repository.GetOrCreateDirectConversation(ctx, bob, alice)
	if err != nil {
		t.Fatalf("GetOrCreateDirectConversation: %v", err)
	}
	isStoredLowestIDFirst := first.Kind == model.ConversationKindDirect &&
		*first.UserLowID == min(alice, bob) &&
		*first.UserHighID == max(alice, bob)
	if !isStoredLowestIDFirst {
		t.Fatalf("first call = %+v, want the users stored lowest ID first", first)
	}
	reversed, err := repository.GetOrCreateDirectConversation(ctx, alice, bob)
	if err != nil || reversed.ID != first.ID {
		t.Fatalf("call in the other order = %+v, %v, want conversation %d", reversed, err, first.ID)
	}
	other, err := repository.GetOrCreateDirectConversation(ctx, alice, carol)
	if err != nil || other.ID == first.ID {
		t.Fatalf("call with someone else = %+v, %v, want a different conversation", other, err)
	}
	if _, err := repository.GetOrCreateDirectConversation(ctx, alice, alice); err == nil {
		t.Fatal("call with yourself succeeded")
	}
}

func TestGetConversationNotFound(t *testing.T) {
	repository := conversation.NewConversationRepository(dbtest.DB(t))
	_, err := repository.GetConversation(t.Context(), 999)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("GetConversation error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestListMessagesPages(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	alice, bob := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com")
	directConversation, err := repository.GetOrCreateDirectConversation(ctx, alice, bob)
	if err != nil {
		t.Fatalf("GetOrCreateDirectConversation: %v", err)
	}
	conversationID := directConversation.ID
	messageIDs := make([]int64, 0, 120)
	for i := range 120 {
		sender := alice
		if i%2 == 1 {
			sender = bob
		}
		body := fmt.Sprintf("message %d", i)
		message, err := repository.CreateMessage(ctx, conversationID, sender, body)
		if err != nil {
			t.Fatalf("CreateMessage: %v", err)
		}
		messageIDs = append(messageIDs, message.ID)
	}

	for _, test := range []struct {
		name   string
		cursor conversation.MessageCursor
		want   []int64
	}{
		{
			name:   "latest",
			cursor: conversation.MessageCursor{},
			want:   messageIDs[70:],
		},
		{
			name:   "older than a message",
			cursor: conversation.MessageCursor{BeforeID: messageIDs[70]},
			want:   messageIDs[20:70],
		},
		{
			name:   "oldest",
			cursor: conversation.MessageCursor{BeforeID: messageIDs[20]},
			want:   messageIDs[:20],
		},
		{
			name:   "older than the first",
			cursor: conversation.MessageCursor{BeforeID: messageIDs[0]},
			want:   nil,
		},
		{
			name:   "newer than a message",
			cursor: conversation.MessageCursor{AfterID: messageIDs[9]},
			want:   messageIDs[10:60],
		},
		{
			name:   "newer than the last",
			cursor: conversation.MessageCursor{AfterID: messageIDs[119]},
			want:   nil,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			messages, err := repository.ListMessages(t.Context(), conversationID, test.cursor)
			if err != nil {
				t.Fatalf("ListMessages: %v", err)
			}
			var gotIDs []int64
			for _, message := range messages {
				gotIDs = append(gotIDs, message.ID)
				if message.Sender.ID != message.SenderID || message.Sender.FirstName == "" {
					t.Errorf("message %d has no sender loaded: %+v", message.ID, message.Sender)
				}
			}
			if !slices.Equal(gotIDs, test.want) {
				t.Fatalf("ListMessages = %v, want %v", gotIDs, test.want)
			}
		})
	}

	carol := newUser(t, db, "carol@example.com")
	otherConversation, err := repository.GetOrCreateDirectConversation(ctx, alice, carol)
	if err != nil {
		t.Fatalf("GetOrCreateDirectConversation: %v", err)
	}
	noCursor := conversation.MessageCursor{}
	messages, err := repository.ListMessages(ctx, otherConversation.ID, noCursor)
	if err != nil || len(messages) != 0 {
		t.Fatalf("ListMessages of another conversation = %v, %v, want nothing", messages, err)
	}
}

func TestCreateMessageRejectsBlankBody(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	alice, bob := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com")
	directConversation, err := repository.GetOrCreateDirectConversation(ctx, alice, bob)
	if err != nil {
		t.Fatalf("GetOrCreateDirectConversation: %v", err)
	}
	for _, body := range []string{"", "   ", "\n\t "} {
		if _, err := repository.CreateMessage(ctx, directConversation.ID, alice, body); err == nil {
			t.Errorf("CreateMessage(%q) succeeded, want an error", body)
		}
	}
}

func TestCountUnreadMessagesAndMarkConversationRead(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	alice, bob := newUser(t, db, "alice@example.com"), newUser(t, db, "bob@example.com")
	directConversation, err := repository.GetOrCreateDirectConversation(ctx, alice, bob)
	if err != nil {
		t.Fatalf("GetOrCreateDirectConversation: %v", err)
	}
	send := func(senderID int64) {
		t.Helper()
		_, err := repository.CreateMessage(ctx, directConversation.ID, senderID, "hello")
		if err != nil {
			t.Fatalf("CreateMessage: %v", err)
		}
	}
	markRead := func(userID int64) {
		t.Helper()
		if err := repository.MarkConversationRead(ctx, directConversation.ID, userID); err != nil {
			t.Fatalf("MarkConversationRead: %v", err)
		}
	}
	assertUnreadCount := func(userID int64, want int64) {
		t.Helper()
		unreadCount, err := repository.CountUnreadMessages(ctx, directConversation.ID, userID)
		if err != nil || unreadCount != want {
			t.Fatalf("unread count of user %d = %d, %v, want %d", userID, unreadCount, err, want)
		}
	}

	assertUnreadCount(bob, 0)
	markRead(bob)
	send(alice)
	send(alice)
	send(bob)
	assertUnreadCount(bob, 2)
	assertUnreadCount(alice, 1)

	markRead(bob)
	assertUnreadCount(bob, 0)
	assertUnreadCount(alice, 1)

	send(alice)
	assertUnreadCount(bob, 1)
	markRead(bob)
	markRead(bob)
	assertUnreadCount(bob, 0)
}

func newUser(t *testing.T, db *gorm.DB, email string) int64 {
	t.Helper()
	params := user.CreateUserParams{
		FirstName:    "Test",
		LastName:     "User",
		Email:        email,
		PasswordHash: "hash",
	}
	created, err := user.NewUserRepository(db).Create(t.Context(), params)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return created.ID
}

func newClass(t *testing.T, db *gorm.DB, treasurerID int64, name string) int64 {
	t.Helper()
	details := model.Class{Name: name, School: "Maple Primary School"}
	created, err := class.NewClassRepository(db).Create(t.Context(), treasurerID, details)
	if err != nil {
		t.Fatalf("create class: %v", err)
	}
	return created.ID
}

func newChild(t *testing.T, db *gorm.DB, parentID int64, name string) int64 {
	t.Helper()
	birthDate := time.Now().AddDate(-8, 0, 0)
	details := model.Child{FirstName: name, LastName: "Test", BirthDate: birthDate}
	created, err := child.NewChildRepository(db).Create(t.Context(), parentID, details)
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	return created.ID
}

func TestGetClassConversationDetails(t *testing.T) {
	ctx := t.Context()
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	classes := class.NewClassRepository(db)
	treasurer := newUser(t, db, "treasurer@example.com")
	parent := newUser(t, db, "parent@example.com")
	secondParent := newUser(t, db, "second-parent@example.com")
	pendingParent := newUser(t, db, "pending-parent@example.com")
	stranger := newUser(t, db, "stranger@example.com")
	classDetails := model.Class{Name: "3B", School: "Maple Primary School"}
	created, err := classes.Create(ctx, treasurer, classDetails)
	if err != nil {
		t.Fatalf("create class: %v", err)
	}

	joinedChild := newChild(t, db, parent, "Lily")
	if _, err := classes.Join(ctx, joinedChild, parent, created.AccessCode); err != nil {
		t.Fatalf("join: %v", err)
	}
	if err := child.NewChildRepository(db).AddParent(ctx, joinedChild, secondParent); err != nil {
		t.Fatalf("add parent: %v", err)
	}
	pendingChild := newChild(t, db, pendingParent, "Amy")
	err = db.Exec("UPDATE classes SET requires_approval = true WHERE id = ?", created.ID).Error
	if err != nil {
		t.Fatal(err)
	}
	if _, err := classes.Join(ctx, pendingChild, pendingParent, created.AccessCode); err != nil {
		t.Fatalf("join request: %v", err)
	}

	for _, participant := range []int64{treasurer, parent, secondParent} {
		details, err := repository.GetClassConversationDetails(ctx, created.ID, participant)
		if err != nil {
			t.Fatalf("GetClassConversationDetails(user %d): %v", participant, err)
		}
		isExpected := details.Class.ID == created.ID &&
			details.Class.Treasurer.ID == treasurer &&
			details.ParentCount == 2
		if !isExpected {
			t.Errorf("details for user %d = %+v, want class %d, treasurer %d, 2 parents",
				participant, details, created.ID, treasurer)
		}
	}
	for name, userID := range map[string]int64{
		"parent of a pending child": pendingParent,
		"stranger":                  stranger,
	} {
		_, err := repository.GetClassConversationDetails(ctx, created.ID, userID)
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Errorf("details for %s: error = %v, want %v", name, err, gorm.ErrRecordNotFound)
		}
	}
	_, err = repository.GetClassConversationDetails(ctx, 999, treasurer)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("details of a missing class: error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestConversationIsCreatedOnceUnderConcurrency(t *testing.T) {
	db := dbtest.DB(t)
	repository := conversation.NewConversationRepository(db)
	treasurer := newUser(t, db, "treasurer@example.com")
	parent := newUser(t, db, "parent@example.com")
	classID := newClass(t, db, treasurer, "3B")

	const callers = 10
	directConversationIDs := make([]int64, callers)
	classConversationIDs := make([]int64, callers)
	var waitGroup sync.WaitGroup
	for i := range callers {
		waitGroup.Go(func() {
			ctx := t.Context()
			directConversation, err := repository.GetOrCreateDirectConversation(
				ctx, parent, treasurer,
			)
			if err != nil {
				t.Errorf("GetOrCreateDirectConversation: %v", err)
				return
			}
			classConversation, err := repository.GetOrCreateClassConversation(ctx, classID)
			if err != nil {
				t.Errorf("GetOrCreateClassConversation: %v", err)
				return
			}
			directConversationIDs[i] = directConversation.ID
			classConversationIDs[i] = classConversation.ID
		})
	}
	waitGroup.Wait()
	for i := range callers {
		if directConversationIDs[i] != directConversationIDs[0] {
			t.Fatalf("callers got different direct conversations: %v", directConversationIDs)
		}
		if classConversationIDs[i] != classConversationIDs[0] {
			t.Fatalf("callers got different class conversations: %v", classConversationIDs)
		}
	}
}
