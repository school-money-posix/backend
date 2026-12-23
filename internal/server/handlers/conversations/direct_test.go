package conversations

import (
	"net/http"
	"strings"
	"testing"

	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/model"
)

const (
	otherParentID = int64(3)
	adminID       = int64(4)
)

func withParentConversations(repository *fakeConversationRepository) {
	repository.directConversations = []conversation.DirectConversation{{
		ID:               20,
		OtherParticipant: model.User{ID: treasurerID, FirstName: "Grace", LastName: "Harper"},
		LastMessage:      &model.Message{Body: "See you", SenderID: treasurerID, CreatedAt: sentAt},
		UnreadCount:      2,
	}, {
		ID:               21,
		OtherParticipant: model.User{ID: adminID, FirstName: "Alan", LastName: "Admin"},
		LastMessage:      &model.Message{Body: "Thanks", SenderID: parentID, CreatedAt: sentAt},
	}, {
		ID:               22,
		OtherParticipant: model.User{ID: otherParentID, FirstName: "Mark", LastName: "Young"},
	}}
	treasurerClassID := classID
	repository.roles = map[int64]conversation.Role{
		treasurerID: {
			Name:      conversation.RoleTreasurer,
			ClassID:   &treasurerClassID,
			ClassName: "3B",
			School:    "Maple Primary School",
		},
		adminID: {Name: conversation.RoleAdmin},
	}
}

func TestListDirectConversations(t *testing.T) {
	repository := newFakeConversationRepository()
	withParentConversations(repository)
	response := serve(t, repository, "GET", "/conversations?search=an", "", parentID)
	got := decode[DirectConversationsResponse](t, response, http.StatusOK)

	want := DirectConversationsResponse{Conversations: []DirectConversationResponse{
		{
			ID: 20,
			OtherParticipant: UserWithRoleResponse{
				UserResponse: UserResponse{ID: treasurerID, FirstName: "Grace", LastName: "Harper"},
				Role:         conversation.RoleTreasurer,
				ClassName:    "3B",
				School:       "Maple Primary School",
			},
			LastMessage: &LastMessageResponse{Body: "See you", CreatedAt: sentAt},
			UnreadCount: 2,
		},
		{
			ID: 21,
			OtherParticipant: UserWithRoleResponse{
				UserResponse: UserResponse{ID: adminID, FirstName: "Alan", LastName: "Admin"},
				Role:         conversation.RoleAdmin,
			},
			LastMessage: &LastMessageResponse{Body: "Thanks", CreatedAt: sentAt, Mine: true},
		},
		{
			ID: 22,
			OtherParticipant: UserWithRoleResponse{
				UserResponse: UserResponse{ID: otherParentID, FirstName: "Mark", LastName: "Young"},
			},
		},
	}}
	assertJSON(t, got, want)
	if repository.search != "an" {
		t.Errorf("search passed on = %q, want %q", repository.search, "an")
	}
}

func TestListDirectConversationsIsNeverNull(t *testing.T) {
	response := serve(t, newFakeConversationRepository(), "GET", "/conversations", "", parentID)
	if body := strings.TrimSpace(response.Body.String()); body != `{"conversations":[]}` {
		t.Fatalf("body = %s, want an empty list", body)
	}
}

func TestStartDirectConversation(t *testing.T) {
	repository := newFakeConversationRepository()
	repository.contactIDs[otherParentID] = true
	response := serve(t, repository, "POST", "/conversations", `{"userId":3}`, parentID)
	got := decode[DirectConversationResponse](t, response, http.StatusCreated)
	isNewConversation := got.ID == 43 &&
		got.OtherParticipant.ID == otherParentID &&
		got.LastMessage == nil &&
		got.UnreadCount == 0
	if !isNewConversation {
		t.Fatalf("created = %+v, want conversation 43 with the other parent and no messages", got)
	}
	if len(repository.startedWithUserIDs) != 1 {
		t.Fatalf("started with = %v, want one conversation", repository.startedWithUserIDs)
	}

	response = serve(t, repository, "POST", "/conversations", `{"userId":3}`, parentID)
	again := decode[DirectConversationResponse](t, response, http.StatusOK)
	if again.ID != got.ID || len(repository.startedWithUserIDs) != 1 {
		t.Fatalf("second call = %+v, started with %v, want the same conversation and nothing new",
			again, repository.startedWithUserIDs)
	}
}

func TestStartDirectConversationWithSomeoneWhoWroteFirst(t *testing.T) {
	repository := newFakeConversationRepository()
	withParentConversations(repository)
	response := serve(t, repository, "POST", "/conversations", `{"userId":3}`, parentID)
	got := decode[DirectConversationResponse](t, response, http.StatusOK)
	if got.ID != 22 || len(repository.startedWithUserIDs) != 0 {
		t.Fatalf("got %+v, started with %v, "+
			"want the existing conversation 22 although the other parent is not a contact",
			got, repository.startedWithUserIDs)
	}
}

func TestStartDirectConversationRules(t *testing.T) {
	for name, test := range map[string]struct {
		body   string
		status int
	}{
		"not a contact": {`{"userId":3}`, http.StatusForbidden},
		"unknown user":  {`{"userId":999}`, http.StatusForbidden},
		"yourself":      {`{"userId":2}`, http.StatusBadRequest},
		"no user":       {`{}`, http.StatusBadRequest},
		"zero":          {`{"userId":0}`, http.StatusBadRequest},
		"not json":      {`hello`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			repository := newFakeConversationRepository()
			response := serve(t, repository, "POST", "/conversations", test.body, parentID)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d (body %q)",
					response.Code, test.status, response.Body.String())
			}
			if len(repository.startedWithUserIDs) != 0 {
				t.Fatalf("started with %v, want nothing", repository.startedWithUserIDs)
			}
		})
	}
}

func TestListContacts(t *testing.T) {
	repository := newFakeConversationRepository()
	repository.contacts = []conversation.Contact{
		{
			User: model.User{ID: treasurerID, FirstName: "Grace", LastName: "Harper"},
			Role: conversation.Role{
				Name:      conversation.RoleTreasurer,
				ClassName: "3B",
				School:    "Maple Primary School",
			},
		},
		{
			User: model.User{ID: otherParentID, FirstName: "Mark", LastName: "Young"},
			Role: conversation.Role{
				Name:      conversation.RoleParent,
				ClassName: "3B",
				ChildName: "Amy",
			},
		},
	}
	response := serve(t, repository, "GET", "/conversations/contacts?search=3b", "", parentID)
	got := decode[ContactsResponse](t, response, http.StatusOK)
	isExpected := len(got.Contacts) == 2 &&
		got.Contacts[0].Role == conversation.RoleTreasurer &&
		got.Contacts[1].ChildName == "Amy" &&
		repository.search == "3b"
	if !isExpected {
		t.Fatalf("contacts = %+v, search %q", got.Contacts, repository.search)
	}
	emptyRepository := newFakeConversationRepository()
	response = serve(t, emptyRepository, "GET", "/conversations/contacts", "", parentID)
	if body := strings.TrimSpace(response.Body.String()); body != `{"contacts":[]}` {
		t.Fatalf("body = %s, want an empty list", body)
	}
}

func TestCountUnreadMessages(t *testing.T) {
	repository := newFakeConversationRepository()
	repository.allUnreadMessagesCount = 7
	response := serve(t, repository, "GET", "/conversations/unread-count", "", parentID)
	got := decode[UnreadCountResponse](t, response, http.StatusOK)
	if got.UnreadCount != 7 {
		t.Fatalf("unread count = %d, want 7", got.UnreadCount)
	}
}

func TestDirectMessages(t *testing.T) {
	repository := newFakeConversationRepository()
	withParentConversations(repository)

	body := `{"body":" hello "}`
	response := serve(t, repository, "POST", "/conversations/20/messages", body, parentID)
	sent := decode[MessageResponse](t, response, http.StatusCreated)
	isTrimmedMessageIn20 := sent.Body == "hello" &&
		sent.Mine &&
		len(repository.messages) == 1 &&
		repository.messages[0].ConversationID == 20
	if !isTrimmedMessageIn20 {
		t.Fatalf("sent = %+v, stored %+v, want a trimmed message in conversation 20",
			sent, repository.messages)
	}
	response = serve(t, repository, "GET", "/conversations/20/messages?before=9", "", parentID)
	listed := decode[MessagesResponse](t, response, http.StatusOK)
	wantCursor := conversation.MessageCursor{BeforeID: 9}
	if len(listed.Messages) != 1 || repository.cursor != wantCursor {
		t.Fatalf("listed = %+v, cursor %+v", listed, repository.cursor)
	}
	response = serve(t, repository, "POST", "/conversations/20/read", "", parentID)
	isRead := response.Code == http.StatusNoContent &&
		len(repository.readConversationIDs) == 1 &&
		repository.readConversationIDs[0] == 20
	if !isRead {
		t.Fatalf("read: status = %d, read %v, want 204 and [20]",
			response.Code, repository.readConversationIDs)
	}
	response = serve(t, repository, "POST", "/conversations/20/messages", `{"body":"  "}`, parentID)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("blank message: status = %d, want 400", response.Code)
	}
}

func TestDirectConversationIsOnlyForItsParticipants(t *testing.T) {
	for _, test := range []struct{ method, path, body string }{
		{"GET", "/conversations/20/messages", ""},
		{"POST", "/conversations/20/messages", `{"body":"hi"}`},
		{"POST", "/conversations/20/read", ""},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			repository := newFakeConversationRepository()
			withParentConversations(repository)
			response := serve(t, repository, test.method, test.path, test.body, otherParentID)
			if response.Code != http.StatusNotFound {
				t.Fatalf("stranger: status = %d, want 404", response.Code)
			}
			unknownPath := strings.Replace(test.path, "/20/", "/99/", 1)
			response = serve(t, repository, test.method, unknownPath, test.body, parentID)
			if response.Code != http.StatusNotFound {
				t.Fatalf("unknown conversation: status = %d, want 404", response.Code)
			}
			badIDPath := strings.Replace(test.path, "/20/", "/x/", 1)
			response = serve(t, repository, test.method, badIDPath, test.body, parentID)
			if response.Code != http.StatusNotFound {
				t.Fatalf("bad conversation id: status = %d, want 404", response.Code)
			}
			response = serve(t, repository, test.method, test.path, test.body, 0)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("no cookie: status = %d, want 401", response.Code)
			}
			if len(repository.messages) != 0 || len(repository.readConversationIDs) != 0 {
				t.Fatalf("a stranger changed the conversation: %+v, read %v",
					repository.messages, repository.readConversationIDs)
			}
		})
	}
}

var directConversationListPaths = []string{
	"/conversations",
	"/conversations/contacts",
	"/conversations/unread-count",
}

func TestDirectConversationRoutesNeedLogin(t *testing.T) {
	for _, path := range directConversationListPaths {
		response := serve(t, newFakeConversationRepository(), "GET", path, "", 0)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without cookie: status = %d, want 401", path, response.Code)
		}
	}
}

func TestDirectConversationRepositoryFailureIs500(t *testing.T) {
	for _, path := range directConversationListPaths {
		repository := newFakeConversationRepository()
		repository.err = http.ErrAbortHandler
		response := serve(t, repository, "GET", path, "", parentID)
		if response.Code != http.StatusInternalServerError {
			t.Errorf("GET %s: status = %d, want 500", path, response.Code)
		}
	}
}
