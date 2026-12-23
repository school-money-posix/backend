package conversation_test

import (
	"errors"
	"slices"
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

type testSchool struct {
	db                       *gorm.DB
	repository               conversation.ConversationRepository
	admin                    int64
	treasurer3B, treasurer4A int64
	parent3B, otherParent3B  int64
	parent4A                 int64
	class3B, class4A         int64
}

func newTestSchool(t *testing.T) testSchool {
	t.Helper()
	ctx := t.Context()
	db := dbtest.DB(t)
	school := testSchool{db: db, repository: conversation.NewConversationRepository(db)}
	createUser := func(firstName, lastName string) int64 {
		params := user.CreateUserParams{
			FirstName:    firstName,
			LastName:     lastName,
			Email:        firstName + "@example.com",
			PasswordHash: "hash",
		}
		created, err := user.NewUserRepository(db).Create(ctx, params)
		if err != nil {
			t.Fatalf("create %s: %v", firstName, err)
		}
		return created.ID
	}
	school.admin = createUser("Alan", "Admin")
	school.treasurer3B = createUser("Grace", "Harper")
	school.parent3B = createUser("Oliver", "Nash")
	school.otherParent3B = createUser("Mark", "Young")
	school.treasurer4A = createUser("Emma", "Lewis")
	school.parent4A = createUser("Sophie", "Moore")
	err := db.Model(&model.User{}).
		Where("id = ?", school.admin).
		Update("role", model.RoleAdmin).
		Error
	if err != nil {
		t.Fatal(err)
	}
	classes := class.NewClassRepository(db)
	createClass := func(treasurerID int64, name, schoolName string) *model.Class {
		details := model.Class{Name: name, School: schoolName}
		created, err := classes.Create(ctx, treasurerID, details)
		if err != nil {
			t.Fatalf("create class: %v", err)
		}
		return created
	}
	class3B := createClass(school.treasurer3B, "3B", "Maple Primary School")
	class4A := createClass(school.treasurer4A, "4A", "Oak Primary School")
	school.class3B, school.class4A = class3B.ID, class4A.ID
	joinClass := func(parentID int64, childName string, joinedClass *model.Class) {
		birthDate := time.Now().AddDate(-8, 0, 0)
		details := model.Child{FirstName: childName, LastName: "Test", BirthDate: birthDate}
		created, err := child.NewChildRepository(db).Create(ctx, parentID, details)
		if err != nil {
			t.Fatalf("create child: %v", err)
		}
		if _, err := classes.Join(ctx, created.ID, parentID, joinedClass.AccessCode); err != nil {
			t.Fatalf("join: %v", err)
		}
	}
	joinClass(school.parent3B, "Lily", class3B)
	joinClass(school.otherParent3B, "Amy", class3B)
	joinClass(school.parent4A, "Jack", class4A)
	return school
}

func contactUserIDs(contacts []conversation.Contact) []int64 {
	userIDs := make([]int64, len(contacts))
	for i, contact := range contacts {
		userIDs[i] = contact.User.ID
	}
	return userIDs
}

func TestListContacts(t *testing.T) {
	school := newTestSchool(t)
	for _, test := range []struct {
		name   string
		user   int64
		search string
		want   []int64
	}{
		{
			name: "parent sees admin, treasurer and parents of own class",
			user: school.parent3B,
			want: []int64{school.admin, school.treasurer3B, school.otherParent3B},
		},
		{
			name: "treasurer sees admin and parents of own class",
			user: school.treasurer3B,
			want: []int64{school.admin, school.parent3B, school.otherParent3B},
		},
		{
			name: "admin sees treasurers only",
			user: school.admin,
			want: []int64{school.treasurer3B, school.treasurer4A},
		},
		{
			name:   "search by name",
			user:   school.parent3B,
			search: "harp",
			want:   []int64{school.treasurer3B},
		},
		{
			name:   "search by full name",
			user:   school.parent3B,
			search: "mark young",
			want:   []int64{school.otherParent3B},
		},
		{
			name:   "search by class",
			user:   school.parent3B,
			search: "3b",
			want:   []int64{school.treasurer3B, school.otherParent3B},
		},
		{
			name:   "search by school",
			user:   school.admin,
			search: "oak",
			want:   []int64{school.treasurer4A},
		},
		{
			name:   "search finds nobody",
			user:   school.parent3B,
			search: "sophie",
			want:   nil,
		},
		{
			name:   "search with wildcard characters is literal",
			user:   school.parent3B,
			search: "%",
			want:   nil,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			contacts, err := school.repository.ListContacts(t.Context(), test.user, test.search)
			if err != nil {
				t.Fatalf("ListContacts: %v", err)
			}
			if !slices.Equal(contactUserIDs(contacts), test.want) {
				t.Fatalf("ListContacts = %v, want %v", contactUserIDs(contacts), test.want)
			}
		})
	}
}

func TestContactRoles(t *testing.T) {
	school := newTestSchool(t)
	contacts, err := school.repository.ListContacts(t.Context(), school.parent3B, "")
	if err != nil {
		t.Fatalf("ListContacts: %v", err)
	}
	roleByUser := map[int64]conversation.Role{}
	for _, contact := range contacts {
		roleByUser[contact.User.ID] = contact.Role
	}

	adminRole := roleByUser[school.admin]
	if adminRole.Name != conversation.RoleAdmin || adminRole.ClassID != nil {
		t.Errorf("admin role = %+v", adminRole)
	}
	treasurerRole := roleByUser[school.treasurer3B]
	isTreasurerOf3B := treasurerRole.Name == conversation.RoleTreasurer &&
		treasurerRole.ClassName == "3B" &&
		treasurerRole.School == "Maple Primary School" &&
		treasurerRole.ChildName == ""
	if !isTreasurerOf3B {
		t.Errorf("treasurer role = %+v", treasurerRole)
	}
	parentRole := roleByUser[school.otherParent3B]
	isParentOfAmyIn3B := parentRole.Name == conversation.RoleParent &&
		parentRole.ClassName == "3B" &&
		parentRole.ChildName == "Amy" &&
		*parentRole.ClassID == school.class3B
	if !isParentOfAmyIn3B {
		t.Errorf("parent role = %+v", parentRole)
	}
}

func TestPendingParentIsNotAContact(t *testing.T) {
	ctx := t.Context()
	school := newTestSchool(t)
	db := school.db
	pendingParent := newUser(t, db, "henry@example.com")
	pendingChild := newChild(t, db, pendingParent, "Ella")
	err := db.Exec("UPDATE classes SET requires_approval = true WHERE id = ?", school.class3B).Error
	if err != nil {
		t.Fatal(err)
	}
	var accessCode string
	err = db.Raw("SELECT access_code FROM classes WHERE id = ?", school.class3B).
		Scan(&accessCode).
		Error
	if err != nil {
		t.Fatal(err)
	}
	classes := class.NewClassRepository(db)
	if _, err := classes.Join(ctx, pendingChild, pendingParent, accessCode); err != nil {
		t.Fatalf("join: %v", err)
	}

	contacts, err := school.repository.ListContacts(ctx, school.parent3B, "")
	want := []int64{school.admin, school.treasurer3B, school.otherParent3B}
	if err != nil || !slices.Equal(contactUserIDs(contacts), want) {
		t.Fatalf("ListContacts = %v, %v, want the pending parent left out",
			contactUserIDs(contacts), err)
	}
	isContact, err := school.repository.IsContact(ctx, school.parent3B, pendingParent)
	if err != nil || isContact {
		t.Fatalf("IsContact for a pending parent = %v, %v, want false", isContact, err)
	}
}

func TestIsContact(t *testing.T) {
	school := newTestSchool(t)
	for _, test := range []struct {
		name        string
		user, other int64
		want        bool
	}{
		{"parent to treasurer", school.parent3B, school.treasurer3B, true},
		{"treasurer to parent", school.treasurer3B, school.parent3B, true},
		{"parent to parent of the same class", school.parent3B, school.otherParent3B, true},
		{"parent to admin", school.parent3B, school.admin, true},
		{"treasurer to admin", school.treasurer3B, school.admin, true},
		{"admin to treasurer", school.admin, school.treasurer3B, true},
		{"admin to parent", school.admin, school.parent3B, false},
		{"parent to parent of another class", school.parent3B, school.parent4A, false},
		{"parent to treasurer of another class", school.parent3B, school.treasurer4A, false},
		{"treasurer to treasurer", school.treasurer3B, school.treasurer4A, false},
		{"to yourself", school.parent3B, school.parent3B, false},
		{"to nobody", school.parent3B, 999, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			isContact, err := school.repository.IsContact(t.Context(), test.user, test.other)
			if err != nil || isContact != test.want {
				t.Fatalf("IsContact(%d, %d) = %v, %v, want %v",
					test.user, test.other, isContact, err, test.want)
			}
		})
	}
}

func TestListRoles(t *testing.T) {
	ctx := t.Context()
	school := newTestSchool(t)
	userIDs := []int64{school.admin, school.treasurer3B, school.parent4A, 999}
	roles, err := school.repository.ListRoles(ctx, userIDs)
	if err != nil {
		t.Fatalf("ListRoles: %v", err)
	}
	if adminRole := roles[school.admin]; adminRole.Name != conversation.RoleAdmin {
		t.Errorf("admin role = %+v", adminRole)
	}
	treasurerRole := roles[school.treasurer3B]
	if treasurerRole.Name != conversation.RoleTreasurer || treasurerRole.ClassName != "3B" {
		t.Errorf("treasurer role = %+v", treasurerRole)
	}
	parentRole := roles[school.parent4A]
	isParentOfJackIn4A := parentRole.Name == conversation.RoleParent &&
		parentRole.ClassName == "4A" &&
		parentRole.ChildName == "Jack"
	if !isParentOfJackIn4A {
		t.Errorf("parent role = %+v", parentRole)
	}
	if _, found := roles[999]; found || len(roles) != 3 {
		t.Errorf("roles = %+v, want the three known users", roles)
	}
	if noRoles, err := school.repository.ListRoles(ctx, nil); err != nil || len(noRoles) != 0 {
		t.Errorf("ListRoles(nil) = %v, %v", noRoles, err)
	}
}

func (school testSchool) sendMessage(t *testing.T, conversationID, senderID int64, body string) {
	t.Helper()
	_, err := school.repository.CreateMessage(t.Context(), conversationID, senderID, body)
	if err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
}

func (school testSchool) markConversationRead(t *testing.T, conversationID, userID int64) {
	t.Helper()
	err := school.repository.MarkConversationRead(t.Context(), conversationID, userID)
	if err != nil {
		t.Fatalf("MarkConversationRead: %v", err)
	}
}

func (school testSchool) directConversationID(t *testing.T, userID, otherUserID int64) int64 {
	t.Helper()
	directConversation, err := school.repository.GetOrCreateDirectConversation(
		t.Context(), userID, otherUserID,
	)
	if err != nil {
		t.Fatalf("GetOrCreateDirectConversation: %v", err)
	}
	return directConversation.ID
}

func directConversationIDs(directConversations []conversation.DirectConversation) []int64 {
	conversationIDs := make([]int64, 0, len(directConversations))
	for _, directConversation := range directConversations {
		conversationIDs = append(conversationIDs, directConversation.ID)
	}
	return conversationIDs
}

func TestListDirectConversations(t *testing.T) {
	ctx := t.Context()
	school := newTestSchool(t)
	withTreasurer := school.directConversationID(t, school.parent3B, school.treasurer3B)
	withOtherParent := school.directConversationID(t, school.parent3B, school.otherParent3B)
	withAdmin := school.directConversationID(t, school.parent3B, school.admin)
	school.directConversationID(t, school.treasurer3B, school.otherParent3B)
	school.sendMessage(t, withTreasurer, school.treasurer3B, "first")
	school.sendMessage(t, withOtherParent, school.otherParent3B, "hi")
	school.sendMessage(t, withTreasurer, school.treasurer3B, "second")
	school.sendMessage(t, withTreasurer, school.parent3B, "reply")

	directConversations, err := school.repository.ListDirectConversations(ctx, school.parent3B, "")
	if err != nil {
		t.Fatalf("ListDirectConversations: %v", err)
	}
	wantOrder := []int64{withTreasurer, withOtherParent, withAdmin}
	if order := directConversationIDs(directConversations); !slices.Equal(order, wantOrder) {
		t.Fatalf("order = %v, want newest message first and the empty one last: %v",
			order, wantOrder)
	}
	first, second, third := directConversations[0], directConversations[1], directConversations[2]
	isFirstExpected := first.OtherParticipant.ID == school.treasurer3B &&
		first.LastMessage != nil &&
		first.LastMessage.Body == "reply" &&
		first.UnreadCount == 2
	if !isFirstExpected {
		t.Errorf("first = %+v, want the treasurer, \"reply\" and 2 unread", first)
	}
	if second.OtherParticipant.ID != school.otherParent3B || second.UnreadCount != 1 {
		t.Errorf("second = %+v, want the other parent and 1 unread", second)
	}
	isThirdExpected := third.OtherParticipant.ID == school.admin &&
		third.LastMessage == nil &&
		third.UnreadCount == 0
	if !isThirdExpected {
		t.Errorf("third = %+v, want the empty one with the admin", third)
	}

	school.markConversationRead(t, withTreasurer, school.parent3B)
	directConversations, _ = school.repository.ListDirectConversations(ctx, school.parent3B, "")
	if directConversations[0].UnreadCount != 0 {
		t.Errorf("unread count after reading = %d, want 0", directConversations[0].UnreadCount)
	}

	for search, want := range map[string][]int64{
		"harp":       {withTreasurer},
		"GRACE":      {withTreasurer},
		"young mark": {withOtherParent},
		"mark young": {withOtherParent},
		"sophie":     nil,
		"%":          nil,
	} {
		directConversations, err := school.repository.ListDirectConversations(
			ctx, school.parent3B, search,
		)
		if err != nil {
			t.Fatalf("ListDirectConversations(%q): %v", search, err)
		}
		if got := directConversationIDs(directConversations); !slices.Equal(got, want) {
			t.Errorf("ListDirectConversations(%q) = %v, want %v", search, got, want)
		}
	}
}

func TestListDirectConversationsOfNewUserIsEmpty(t *testing.T) {
	school := newTestSchool(t)
	directConversations, err := school.repository.ListDirectConversations(
		t.Context(), school.parent4A, "",
	)
	if err != nil || len(directConversations) != 0 {
		t.Fatalf("ListDirectConversations = %v, %v, want nothing", directConversations, err)
	}
}

func TestGetDirectConversation(t *testing.T) {
	ctx := t.Context()
	school := newTestSchool(t)
	conversationID := school.directConversationID(t, school.parent3B, school.treasurer3B)

	for _, participant := range []int64{school.parent3B, school.treasurer3B} {
		directConversation, err := school.repository.GetDirectConversation(
			ctx, conversationID, participant,
		)
		if err != nil || directConversation.ID != conversationID {
			t.Fatalf("GetDirectConversation(user %d) = %+v, %v",
				participant, directConversation, err)
		}
		wantOther := school.parent3B + school.treasurer3B - participant
		if directConversation.OtherParticipant.ID != wantOther {
			t.Errorf("other participant for user %d = %d, want %d",
				participant, directConversation.OtherParticipant.ID, wantOther)
		}
	}
	_, err := school.repository.GetDirectConversation(ctx, conversationID, school.otherParent3B)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirectConversation by a stranger: error = %v, want %v",
			err, gorm.ErrRecordNotFound)
	}
	classConversation, err := school.repository.GetOrCreateClassConversation(ctx, school.class3B)
	if err != nil {
		t.Fatal(err)
	}
	_, err = school.repository.GetDirectConversation(ctx, classConversation.ID, school.parent3B)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirectConversation of a class conversation: error = %v, want %v",
			err, gorm.ErrRecordNotFound)
	}

	found, err := school.repository.GetDirectConversationBetween(
		ctx, school.treasurer3B, school.parent3B,
	)
	if err != nil || found.ID != conversationID {
		t.Errorf("GetDirectConversationBetween = %+v, %v, want conversation %d",
			found, err, conversationID)
	}
	_, err = school.repository.GetDirectConversationBetween(
		ctx, school.parent3B, school.otherParent3B,
	)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("GetDirectConversationBetween without a conversation: error = %v, want %v",
			err, gorm.ErrRecordNotFound)
	}
}

func TestCountAllUnreadMessages(t *testing.T) {
	ctx := t.Context()
	school := newTestSchool(t)
	classConversation, err := school.repository.GetOrCreateClassConversation(ctx, school.class3B)
	if err != nil {
		t.Fatal(err)
	}
	class4AConversation, err := school.repository.GetOrCreateClassConversation(ctx, school.class4A)
	if err != nil {
		t.Fatal(err)
	}
	withTreasurer := school.directConversationID(t, school.parent3B, school.treasurer3B)
	otherParentWithTreasurer := school.directConversationID(
		t, school.otherParent3B, school.treasurer3B,
	)

	school.sendMessage(t, classConversation.ID, school.treasurer3B, "to the class")
	school.sendMessage(t, classConversation.ID, school.parent3B, "my own message")
	school.sendMessage(t, class4AConversation.ID, school.treasurer4A, "another class")
	school.sendMessage(t, withTreasurer, school.treasurer3B, "just you")
	school.sendMessage(t, otherParentWithTreasurer, school.otherParent3B, "not for the parent")

	for _, test := range []struct {
		name string
		user int64
		want int64
	}{
		{"parent: class message and direct message", school.parent3B, 2},
		{"other parent: treasurer and parent in the class conversation", school.otherParent3B, 2},
		{"parent of 4A: class 4A conversation", school.parent4A, 1},
		{"admin", school.admin, 0},
	} {
		unreadCount, err := school.repository.CountAllUnreadMessages(ctx, test.user)
		if err != nil || unreadCount != test.want {
			t.Errorf("%s: unread count = %d, %v, want %d", test.name, unreadCount, err, test.want)
		}
	}

	school.markConversationRead(t, withTreasurer, school.parent3B)
	school.markConversationRead(t, classConversation.ID, school.parent3B)
	unreadCount, err := school.repository.CountAllUnreadMessages(ctx, school.parent3B)
	if err != nil || unreadCount != 0 {
		t.Errorf("parent unread count after reading = %d, %v, want 0", unreadCount, err)
	}
}
