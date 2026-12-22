package chat

import (
	"net/http"
	"strings"
	"testing"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/model"
)

const (
	otherParentID = int64(3)
	adminID       = int64(4)
)

func withParentConversations(f *fakeChats) {
	f.direct = []chat.DirectConversation{{
		ID:     20,
		Other:  model.User{ID: treasurerID, FirstName: "Grace", LastName: "Harper"},
		Last:   &model.Message{Body: "See you", SenderID: treasurerID, CreatedAt: sentAt},
		Unread: 2,
	}, {
		ID:    21,
		Other: model.User{ID: adminID, FirstName: "Alan", LastName: "Admin"},
		Last:  &model.Message{Body: "Thanks", SenderID: parentID, CreatedAt: sentAt},
	}, {
		ID:    22,
		Other: model.User{ID: otherParentID, FirstName: "Mark", LastName: "Young"},
	}}
	classID := classID
	f.describe = map[int64]chat.Context{
		treasurerID: {Role: chat.RoleTreasurer, ClassID: &classID, ClassName: "3B", School: "Maple Primary School"},
		adminID:     {Role: chat.RoleAdmin},
	}
}

func TestListConversations(t *testing.T) {
	chats := newChats()
	withParentConversations(chats)
	got := decode[ConversationsResponse](t, serve(t, chats, "GET", "/conversations?q=an", "", parentID), http.StatusOK)

	want := ConversationsResponse{Conversations: []ConversationResponse{
		{ID: 20, Participant: ParticipantResponse{PersonResponse: PersonResponse{ID: treasurerID, FirstName: "Grace", LastName: "Harper"}, Role: chat.RoleTreasurer, ClassName: "3B", School: "Maple Primary School"},
			LastMessage: &LastMessageResponse{Body: "See you", CreatedAt: sentAt}, Unread: 2},
		{ID: 21, Participant: ParticipantResponse{PersonResponse: PersonResponse{ID: adminID, FirstName: "Alan", LastName: "Admin"}, Role: chat.RoleAdmin},
			LastMessage: &LastMessageResponse{Body: "Thanks", CreatedAt: sentAt, Mine: true}},
		{ID: 22, Participant: ParticipantResponse{PersonResponse: PersonResponse{ID: otherParentID, FirstName: "Mark", LastName: "Young"}}},
	}}
	assertJSON(t, got, want)
	if chats.query != "an" {
		t.Errorf("query passed on = %q, want %q", chats.query, "an")
	}
}

func TestListConversationsIsNeverNull(t *testing.T) {
	rec := serve(t, newChats(), "GET", "/conversations", "", parentID)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"conversations":[]}` {
		t.Fatalf("body = %s, want an empty list", got)
	}
}

func TestStartConversation(t *testing.T) {
	chats := newChats()
	chats.allowed[otherParentID] = true
	got := decode[ConversationResponse](t, serve(t, chats, "POST", "/conversations", `{"userId":3}`, parentID), http.StatusCreated)
	if got.ID != 43 || got.Participant.ID != otherParentID || got.LastMessage != nil || got.Unread != 0 {
		t.Fatalf("created = %+v, want conversation 43 with the other parent and no messages", got)
	}
	if len(chats.started) != 1 {
		t.Fatalf("started = %v, want one conversation", chats.started)
	}

	again := decode[ConversationResponse](t, serve(t, chats, "POST", "/conversations", `{"userId":3}`, parentID), http.StatusOK)
	if again.ID != got.ID || len(chats.started) != 1 {
		t.Fatalf("second call = %+v, started %v, want the same conversation and nothing new", again, chats.started)
	}
}

func TestStartConversationWithSomeoneWhoWroteFirst(t *testing.T) {
	chats := newChats() // the other parent is not allowed any more, but the conversation exists
	withParentConversations(chats)
	got := decode[ConversationResponse](t, serve(t, chats, "POST", "/conversations", `{"userId":3}`, parentID), http.StatusOK)
	if got.ID != 22 || len(chats.started) != 0 {
		t.Fatalf("got %+v, started %v, want the existing conversation 22", got, chats.started)
	}
}

func TestStartConversationRules(t *testing.T) {
	for name, tt := range map[string]struct {
		body   string
		status int
	}{
		"not allowed":  {`{"userId":3}`, http.StatusForbidden},
		"unknown user": {`{"userId":999}`, http.StatusForbidden},
		"yourself":     {`{"userId":2}`, http.StatusBadRequest},
		"no user":      {`{}`, http.StatusBadRequest},
		"zero":         {`{"userId":0}`, http.StatusBadRequest},
		"not json":     {`hello`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			chats := newChats()
			if rec := serve(t, chats, "POST", "/conversations", tt.body, parentID); rec.Code != tt.status {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.status, rec.Body.String())
			}
			if len(chats.started) != 0 {
				t.Fatalf("started %v, want nothing", chats.started)
			}
		})
	}
}

func TestListCandidates(t *testing.T) {
	chats := newChats()
	chats.candidates = []chat.Candidate{
		{User: model.User{ID: treasurerID, FirstName: "Grace", LastName: "Harper"}, Context: chat.Context{Role: chat.RoleTreasurer, ClassName: "3B", School: "Maple Primary School"}},
		{User: model.User{ID: otherParentID, FirstName: "Mark", LastName: "Young"}, Context: chat.Context{Role: chat.RoleParent, ClassName: "3B", ChildName: "Amy"}},
	}
	got := decode[CandidatesResponse](t, serve(t, chats, "GET", "/conversations/candidates?q=3b", "", parentID), http.StatusOK)
	if len(got.Candidates) != 2 || got.Candidates[1].ChildName != "Amy" || got.Candidates[0].Role != chat.RoleTreasurer || chats.query != "3b" {
		t.Fatalf("candidates = %+v, query %q", got.Candidates, chats.query)
	}
	if rec := serve(t, newChats(), "GET", "/conversations/candidates", "", parentID); strings.TrimSpace(rec.Body.String()) != `{"candidates":[]}` {
		t.Fatalf("body = %s, want an empty list", rec.Body.String())
	}
}

func TestUnreadCount(t *testing.T) {
	chats := newChats()
	chats.total = 7
	got := decode[UnreadResponse](t, serve(t, chats, "GET", "/conversations/unread-count", "", parentID), http.StatusOK)
	if got.Unread != 7 {
		t.Fatalf("unread = %d, want 7", got.Unread)
	}
}

func TestConversationMessages(t *testing.T) {
	chats := newChats()
	withParentConversations(chats)

	sent := decode[MessageResponse](t, serve(t, chats, "POST", "/conversations/20/messages", `{"body":" hello "}`, parentID), http.StatusCreated)
	if sent.Body != "hello" || !sent.Mine || len(chats.messages) != 1 || chats.messages[0].ConversationID != 20 {
		t.Fatalf("sent = %+v, stored %+v, want a trimmed message in conversation 20", sent, chats.messages)
	}
	listed := decode[MessagesResponse](t, serve(t, chats, "GET", "/conversations/20/messages?before=9&limit=5", "", parentID), http.StatusOK)
	if len(listed.Messages) != 1 || chats.page != (chat.MessagePage{Limit: 5, Before: 9}) {
		t.Fatalf("listed = %+v, page %+v", listed, chats.page)
	}
	if rec := serve(t, chats, "POST", "/conversations/20/read", "", parentID); rec.Code != http.StatusNoContent || len(chats.read) != 1 || chats.read[0] != 20 {
		t.Fatalf("read: status = %d, read %v, want 204 and [20]", rec.Code, chats.read)
	}
	if rec := serve(t, chats, "POST", "/conversations/20/messages", `{"body":"  "}`, parentID); rec.Code != http.StatusBadRequest {
		t.Fatalf("blank message: status = %d, want 400", rec.Code)
	}
}

func TestConversationIsOnlyForItsParticipants(t *testing.T) {
	for _, tt := range []struct{ method, path, body string }{
		{"GET", "/conversations/20/messages", ""},
		{"POST", "/conversations/20/messages", `{"body":"hi"}`},
		{"POST", "/conversations/20/read", ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			chats := newChats()
			withParentConversations(chats)
			if rec := serve(t, chats, tt.method, tt.path, tt.body, otherParentID); rec.Code != http.StatusNotFound {
				t.Fatalf("stranger: status = %d, want 404", rec.Code)
			}
			if rec := serve(t, chats, tt.method, strings.Replace(tt.path, "/20/", "/99/", 1), tt.body, parentID); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown conversation: status = %d, want 404", rec.Code)
			}
			if rec := serve(t, chats, tt.method, strings.Replace(tt.path, "/20/", "/x/", 1), tt.body, parentID); rec.Code != http.StatusNotFound {
				t.Fatalf("bad conversation id: status = %d, want 404", rec.Code)
			}
			if rec := serve(t, chats, tt.method, tt.path, tt.body, 0); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no cookie: status = %d, want 401", rec.Code)
			}
			if len(chats.messages) != 0 || len(chats.read) != 0 {
				t.Fatalf("a stranger changed the conversation: %+v, read %v", chats.messages, chats.read)
			}
		})
	}
}

func TestConversationRoutesNeedLogin(t *testing.T) {
	for _, path := range []string{"/conversations", "/conversations/candidates", "/conversations/unread-count"} {
		if rec := serve(t, newChats(), "GET", path, "", 0); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without cookie: status = %d, want 401", path, rec.Code)
		}
	}
}

func TestConversationStoreFailureIs500(t *testing.T) {
	for _, path := range []string{"/conversations", "/conversations/candidates", "/conversations/unread-count"} {
		chats := newChats()
		chats.err = http.ErrAbortHandler
		if rec := serve(t, chats, "GET", path, "", parentID); rec.Code != http.StatusInternalServerError {
			t.Errorf("GET %s: status = %d, want 500", path, rec.Code)
		}
	}
}
