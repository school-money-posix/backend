package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	treasurerID = int64(1)
	parentID    = int64(2)
	classID     = int64(5)
)

var sentAt = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

type fakeChats struct {
	err      error
	members  map[int64]bool
	created  int
	messages []model.Message
	page     chat.MessagePage
	read     []int64
	unread   int64

	direct     []chat.DirectConversation // conversations of parentID
	candidates []chat.Candidate
	allowed    map[int64]bool // who parentID may start a conversation with
	describe   map[int64]chat.Context
	started    []int64
	query      string
	total      int64
}

func newChats() *fakeChats {
	return &fakeChats{members: map[int64]bool{treasurerID: true, parentID: true}, allowed: map[int64]bool{}}
}

func (f *fakeChats) ClassChat(_ context.Context, id, userID int64) (*chat.ClassChat, error) {
	if id != classID || !f.members[userID] {
		return nil, gorm.ErrRecordNotFound
	}
	return &chat.ClassChat{
		Class:       model.Class{ID: classID, Name: "3B", School: "Maple Primary School", Treasurer: model.User{ID: treasurerID, FirstName: "Grace", LastName: "Harper"}},
		ParentCount: 12,
	}, nil
}

func (f *fakeChats) ClassConversation(context.Context, int64) (*model.Conversation, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.created++
	return &model.Conversation{ID: 9, Kind: model.ConversationKindClass}, nil
}

func (f *fakeChats) CreateMessage(_ context.Context, conversationID, senderID int64, body string) (*model.Message, error) {
	m := model.Message{ID: int64(len(f.messages) + 1), ConversationID: conversationID, SenderID: senderID, Body: body, CreatedAt: sentAt, Sender: model.User{ID: senderID, FirstName: "Oliver", LastName: "Nash"}}
	f.messages = append(f.messages, m)
	return &m, nil
}

func (f *fakeChats) ListMessages(_ context.Context, _ int64, page chat.MessagePage) ([]model.Message, error) {
	f.page = page
	return f.messages, nil
}

func (f *fakeChats) MarkRead(_ context.Context, conversationID, _ int64) error {
	f.read = append(f.read, conversationID)
	return nil
}

func (f *fakeChats) Unread(context.Context, int64, int64) (int64, error) {
	return f.unread, nil
}

func TestGetClassChat(t *testing.T) {
	chats := newChats()
	chats.unread = 3
	got := decode[ClassChatResponse](t, serve(t, chats, "GET", "/classes/5/chat", "", parentID), http.StatusOK)
	want := ClassChatResponse{ClassID: classID, Name: "3B", School: "Maple Primary School", Treasurer: PersonResponse{ID: treasurerID, FirstName: "Grace", LastName: "Harper"}, ParentCount: 12, Unread: 3}
	assertJSON(t, got, want)
}

func TestClassChatIsOnlyForMembers(t *testing.T) {
	for _, tt := range []struct{ method, path, body string }{
		{"GET", "/classes/5/chat", ""},
		{"GET", "/classes/5/chat/messages", ""},
		{"POST", "/classes/5/chat/messages", `{"body":"hi"}`},
		{"POST", "/classes/5/chat/read", ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			chats := newChats()
			if rec := serve(t, chats, tt.method, tt.path, tt.body, 99); rec.Code != http.StatusNotFound {
				t.Fatalf("stranger: status = %d, want 404", rec.Code)
			}
			if rec := serve(t, chats, tt.method, strings.Replace(tt.path, "/5/", "/6/", 1), tt.body, parentID); rec.Code != http.StatusNotFound {
				t.Fatalf("other class: status = %d, want 404", rec.Code)
			}
			if rec := serve(t, chats, tt.method, strings.Replace(tt.path, "/5/", "/abc/", 1), tt.body, parentID); rec.Code != http.StatusNotFound {
				t.Fatalf("bad class id: status = %d, want 404", rec.Code)
			}
			if rec := serve(t, chats, tt.method, tt.path, tt.body, 0); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no cookie: status = %d, want 401", rec.Code)
			}
			if len(chats.messages) != 0 || len(chats.read) != 0 {
				t.Fatalf("a non-member changed the chat: %+v, read %v", chats.messages, chats.read)
			}
		})
	}
}

func TestSendClassMessage(t *testing.T) {
	chats := newChats()
	got := decode[MessageResponse](t, serve(t, chats, "POST", "/classes/5/chat/messages", `{"body":"  Hello everyone \n"}`, parentID), http.StatusCreated)
	want := MessageResponse{ID: 1, Body: "Hello everyone", CreatedAt: sentAt, Sender: PersonResponse{ID: parentID, FirstName: "Oliver", LastName: "Nash"}, Mine: true}
	assertJSON(t, got, want)
	if len(chats.messages) != 1 || chats.messages[0].ConversationID != 9 || chats.messages[0].Body != "Hello everyone" {
		t.Fatalf("stored messages = %+v, want one trimmed message in conversation 9", chats.messages)
	}
}

func TestSendClassMessageValidation(t *testing.T) {
	for name, body := range map[string]string{
		"missing body": `{}`,
		"empty":        `{"body":""}`,
		"blank":        `{"body":"  \n "}`,
		"too long":     `{"body":"` + strings.Repeat("a", 2001) + `"}`,
		"not json":     `hello`,
	} {
		t.Run(name, func(t *testing.T) {
			chats := newChats()
			if rec := serve(t, chats, "POST", "/classes/5/chat/messages", body, parentID); rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %q)", rec.Code, rec.Body.String())
			}
			if len(chats.messages) != 0 {
				t.Fatalf("stored %+v, want nothing", chats.messages)
			}
		})
	}
	chats := newChats()
	long := strings.Repeat("é", 2000)
	if rec := serve(t, chats, "POST", "/classes/5/chat/messages", `{"body":"`+long+`"}`, parentID); rec.Code != http.StatusCreated {
		t.Fatalf("2000 characters: status = %d, want 201", rec.Code)
	}
}

func TestListClassMessages(t *testing.T) {
	chats := newChats()
	serve(t, chats, "POST", "/classes/5/chat/messages", `{"body":"one"}`, parentID)

	got := decode[MessagesResponse](t, serve(t, chats, "GET", "/classes/5/chat/messages", "", treasurerID), http.StatusOK)
	if len(got.Messages) != 1 || got.Messages[0].Mine {
		t.Fatalf("messages = %+v, want one message that is not mine", got.Messages)
	}
	if chats.page != (chat.MessagePage{Limit: 50}) {
		t.Fatalf("default page = %+v, want the latest 50", chats.page)
	}

	decode[MessagesResponse](t, serve(t, chats, "GET", "/classes/5/chat/messages?limit=10&before=7", "", treasurerID), http.StatusOK)
	if chats.page != (chat.MessagePage{Limit: 10, Before: 7}) {
		t.Fatalf("page = %+v, want 10 before 7", chats.page)
	}
	decode[MessagesResponse](t, serve(t, chats, "GET", "/classes/5/chat/messages?after=3", "", treasurerID), http.StatusOK)
	if chats.page != (chat.MessagePage{Limit: 50, After: 3}) {
		t.Fatalf("page = %+v, want 50 after 3", chats.page)
	}
}

func TestListClassMessagesIsNeverNull(t *testing.T) {
	rec := serve(t, newChats(), "GET", "/classes/5/chat/messages", "", parentID)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"messages":[]}` {
		t.Fatalf("body = %s, want an empty list", got)
	}
}

func TestListClassMessagesRejectsBadPaging(t *testing.T) {
	for _, query := range []string{"limit=0", "limit=101", "limit=x", "before=0", "before=x", "after=-1", "before=1&after=2"} {
		if rec := serve(t, newChats(), "GET", "/classes/5/chat/messages?"+query, "", parentID); rec.Code != http.StatusBadRequest {
			t.Errorf("?%s: status = %d, want 400", query, rec.Code)
		}
	}
}

func TestReadClassChat(t *testing.T) {
	chats := newChats()
	if rec := serve(t, chats, "POST", "/classes/5/chat/read", "", parentID); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if len(chats.read) != 1 || chats.read[0] != 9 {
		t.Fatalf("read conversations = %v, want [9]", chats.read)
	}
}

func TestStoreFailureIs500(t *testing.T) {
	chats := newChats()
	chats.err = context.DeadlineExceeded
	if rec := serve(t, chats, "GET", "/classes/5/chat/messages", "", parentID); rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func serve(t *testing.T, chats *fakeChats, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(chats, nil).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if userID != 0 {
		token, err := jwt.Generate(userID, model.RoleUser)
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		req.AddCookie(&http.Cookie{Name: cookies.AccessToken, Value: token})
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return v
}

func assertJSON(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("got %s, want %s", g, w)
	}
}

func (f *fakeChats) DirectConversation(_ context.Context, _, otherID int64) (*model.Conversation, error) {
	f.started = append(f.started, otherID)
	f.direct = append(f.direct, chat.DirectConversation{ID: 40 + otherID, Other: model.User{ID: otherID, FirstName: "New", LastName: "Person"}})
	return &model.Conversation{ID: 40 + otherID}, nil
}

func (f *fakeChats) FindDirect(_ context.Context, _, otherID int64) (*model.Conversation, error) {
	for _, d := range f.direct {
		if d.Other.ID == otherID {
			return &model.Conversation{ID: d.ID}, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeChats) GetDirect(_ context.Context, id, userID int64) (*chat.DirectConversation, error) {
	if userID != parentID {
		return nil, gorm.ErrRecordNotFound
	}
	for _, d := range f.direct {
		if d.ID == id {
			return &d, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeChats) ListDirect(_ context.Context, _ int64, query string) ([]chat.DirectConversation, error) {
	f.query = query
	return f.direct, f.err
}

func (f *fakeChats) Candidates(_ context.Context, _ int64, query string) ([]chat.Candidate, error) {
	f.query = query
	return f.candidates, f.err
}

func (f *fakeChats) CanStartDirect(_ context.Context, _, otherID int64) (bool, error) {
	return f.allowed[otherID], nil
}

func (f *fakeChats) DescribeUsers(context.Context, []int64) (map[int64]chat.Context, error) {
	return f.describe, nil
}

func (f *fakeChats) TotalUnread(context.Context, int64) (int64, error) {
	return f.total, f.err
}
