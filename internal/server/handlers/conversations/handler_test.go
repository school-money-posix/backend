package conversations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/pubsub"
	"school-money-posix/backend/internal/pubsub/memory"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	treasurerID    = int64(1)
	parentID       = int64(2)
	classID        = int64(5)
	frontendOrigin = "http://localhost:3000"
)

var (
	sentAt     = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	jwtManager = util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)
)

type fakeConversationRepository struct {
	err                    error
	classParticipants      map[int64]bool
	messages               []model.Message
	cursor                 conversation.MessageCursor
	readConversationIDs    []int64
	unreadCount            atomic.Int64
	unreadCountRequests    atomic.Int64
	directConversations    []conversation.DirectConversation
	contacts               []conversation.Contact
	contactIDs             map[int64]bool
	roles                  map[int64]conversation.Role
	startedWithUserIDs     []int64
	search                 string
	allUnreadMessagesCount int64
}

func newFakeConversationRepository() *fakeConversationRepository {
	return &fakeConversationRepository{
		classParticipants: map[int64]bool{treasurerID: true, parentID: true},
		contactIDs:        map[int64]bool{},
	}
}

func (repository *fakeConversationRepository) GetClassConversationDetails(
	_ context.Context, requestedClassID, userID int64,
) (*conversation.ClassConversationDetails, error) {
	if requestedClassID != classID || !repository.classParticipants[userID] {
		return nil, gorm.ErrRecordNotFound
	}
	treasurer := model.User{ID: treasurerID, FirstName: "Grace", LastName: "Harper"}
	return &conversation.ClassConversationDetails{
		Class: model.Class{
			ID:        classID,
			Name:      "3B",
			School:    "Maple Primary School",
			Treasurer: treasurer,
		},
		ParentCount: 12,
	}, nil
}

func (repository *fakeConversationRepository) GetOrCreateClassConversation(
	context.Context, int64,
) (*model.Conversation, error) {
	if repository.err != nil {
		return nil, repository.err
	}
	return &model.Conversation{ID: 9, Kind: model.ConversationKindClass}, nil
}

func (repository *fakeConversationRepository) CreateMessage(
	_ context.Context, conversationID, senderID int64, body string,
) (*model.Message, error) {
	message := model.Message{
		ID:             int64(len(repository.messages) + 1),
		ConversationID: conversationID,
		SenderID:       senderID,
		Body:           body,
		CreatedAt:      sentAt,
		Sender:         model.User{ID: senderID, FirstName: "Oliver", LastName: "Nash"},
	}
	repository.messages = append(repository.messages, message)
	return &message, nil
}

func (repository *fakeConversationRepository) ListMessages(
	_ context.Context, _ int64, cursor conversation.MessageCursor,
) ([]model.Message, error) {
	repository.cursor = cursor
	return repository.messages, nil
}

func (repository *fakeConversationRepository) MarkConversationRead(
	_ context.Context, conversationID, _ int64,
) error {
	repository.readConversationIDs = append(repository.readConversationIDs, conversationID)
	return nil
}

func (repository *fakeConversationRepository) CountUnreadMessages(
	context.Context, int64, int64,
) (int64, error) {
	repository.unreadCountRequests.Add(1)
	return repository.unreadCount.Load(), nil
}

func TestGetClassConversation(t *testing.T) {
	repository := newFakeConversationRepository()
	repository.unreadCount.Store(3)
	response := serve(t, repository, "GET", "/classes/5/conversation", "", parentID)
	got := decode[ClassConversationResponse](t, response, http.StatusOK)
	want := ClassConversationResponse{
		ClassID:     classID,
		ClassName:   "3B",
		School:      "Maple Primary School",
		Treasurer:   UserResponse{ID: treasurerID, FirstName: "Grace", LastName: "Harper"},
		ParentCount: 12,
		UnreadCount: 3,
	}
	assertJSON(t, got, want)
}

func TestClassConversationIsOnlyForParticipants(t *testing.T) {
	for _, test := range []struct{ method, path, body string }{
		{"GET", "/classes/5/conversation", ""},
		{"GET", "/classes/5/conversation/messages", ""},
		{"POST", "/classes/5/conversation/messages", `{"body":"hi"}`},
		{"POST", "/classes/5/conversation/read", ""},
	} {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			repository := newFakeConversationRepository()
			response := serve(t, repository, test.method, test.path, test.body, 99)
			if response.Code != http.StatusNotFound {
				t.Fatalf("stranger: status = %d, want 404", response.Code)
			}
			otherClassPath := strings.Replace(test.path, "/5/", "/6/", 1)
			response = serve(t, repository, test.method, otherClassPath, test.body, parentID)
			if response.Code != http.StatusNotFound {
				t.Fatalf("other class: status = %d, want 404", response.Code)
			}
			badClassIDPath := strings.Replace(test.path, "/5/", "/abc/", 1)
			response = serve(t, repository, test.method, badClassIDPath, test.body, parentID)
			if response.Code != http.StatusNotFound {
				t.Fatalf("bad class id: status = %d, want 404", response.Code)
			}
			response = serve(t, repository, test.method, test.path, test.body, 0)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("no cookie: status = %d, want 401", response.Code)
			}
			if len(repository.messages) != 0 || len(repository.readConversationIDs) != 0 {
				t.Fatalf("a non-participant changed the conversation: %+v, read %v",
					repository.messages, repository.readConversationIDs)
			}
		})
	}
}

func TestSendClassMessage(t *testing.T) {
	repository := newFakeConversationRepository()
	body := `{"body":"  Hello everyone \n"}`
	response := serve(t, repository, "POST", "/classes/5/conversation/messages", body, parentID)
	got := decode[MessageResponse](t, response, http.StatusCreated)
	want := MessageResponse{
		ID:        1,
		Body:      "Hello everyone",
		CreatedAt: sentAt,
		Sender:    UserResponse{ID: parentID, FirstName: "Oliver", LastName: "Nash"},
		Mine:      true,
	}
	assertJSON(t, got, want)
	isOneTrimmedMessage := len(repository.messages) == 1 &&
		repository.messages[0].ConversationID == 9 &&
		repository.messages[0].Body == "Hello everyone"
	if !isOneTrimmedMessage {
		t.Fatalf("stored messages = %+v, want one trimmed message in conversation 9",
			repository.messages)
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
			repository := newFakeConversationRepository()
			path := "/classes/5/conversation/messages"
			response := serve(t, repository, "POST", path, body, parentID)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %q)", response.Code, response.Body.String())
			}
			if len(repository.messages) != 0 {
				t.Fatalf("stored %+v, want nothing", repository.messages)
			}
		})
	}
	repository := newFakeConversationRepository()
	longBody := `{"body":"` + strings.Repeat("é", 2000) + `"}`
	response := serve(t, repository, "POST", "/classes/5/conversation/messages", longBody, parentID)
	if response.Code != http.StatusCreated {
		t.Fatalf("2000 characters: status = %d, want 201", response.Code)
	}
}

func TestListClassMessages(t *testing.T) {
	repository := newFakeConversationRepository()
	body := `{"body":"one"}`
	serve(t, repository, "POST", "/classes/5/conversation/messages", body, parentID)

	for query, wantCursor := range map[string]conversation.MessageCursor{
		"":          {},
		"?before=7": {BeforeID: 7},
		"?after=3":  {AfterID: 3},
	} {
		path := "/classes/5/conversation/messages" + query
		response := serve(t, repository, "GET", path, "", treasurerID)
		got := decode[MessagesResponse](t, response, http.StatusOK)
		if len(got.Messages) != 1 || got.Messages[0].Mine {
			t.Fatalf("%q: messages = %+v, want one message that is not mine", query, got.Messages)
		}
		if repository.cursor != wantCursor {
			t.Fatalf("%q: cursor = %+v, want %+v", query, repository.cursor, wantCursor)
		}
	}
}

func TestListClassMessagesIsNeverNull(t *testing.T) {
	repository := newFakeConversationRepository()
	response := serve(t, repository, "GET", "/classes/5/conversation/messages", "", parentID)
	if body := strings.TrimSpace(response.Body.String()); body != `{"messages":[]}` {
		t.Fatalf("body = %s, want an empty list", body)
	}
}

func TestListClassMessagesRejectsBadCursor(t *testing.T) {
	for _, query := range []string{"before=0", "before=x", "after=-1", "before=1&after=2"} {
		repository := newFakeConversationRepository()
		path := "/classes/5/conversation/messages?" + query
		response := serve(t, repository, "GET", path, "", parentID)
		if response.Code != http.StatusBadRequest {
			t.Errorf("?%s: status = %d, want 400", query, response.Code)
		}
	}
}

func TestMarkClassConversationRead(t *testing.T) {
	repository := newFakeConversationRepository()
	response := serve(t, repository, "POST", "/classes/5/conversation/read", "", parentID)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", response.Code)
	}
	if len(repository.readConversationIDs) != 1 || repository.readConversationIDs[0] != 9 {
		t.Fatalf("read conversations = %v, want [9]", repository.readConversationIDs)
	}
}

func TestRepositoryFailureIs500(t *testing.T) {
	repository := newFakeConversationRepository()
	repository.err = context.DeadlineExceeded
	response := serve(t, repository, "GET", "/classes/5/conversation/messages", "", parentID)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
}

func serve(
	t *testing.T,
	repository *fakeConversationRepository,
	method, path, body string,
	userID int64,
) *httptest.ResponseRecorder {
	t.Helper()
	return serveRouter(t, newRouter(repository, memory.NewPubSub()), method, path, body, userID)
}

func serveRouter(
	t *testing.T, router *gin.Engine, method, path, body string, userID int64,
) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if userID != 0 {
		request.AddCookie(accessTokenCookie(t, userID))
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func newRouter(repository *fakeConversationRepository, pubSub pubsub.PubSub) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	protected := router.Group("/", middleware.Auth(jwtManager))
	NewHandler(repository, nil, pubSub, frontendOrigin).RegisterRoutes(protected)
	return router
}

func accessTokenCookie(t *testing.T, userID int64) *http.Cookie {
	t.Helper()
	token, err := jwtManager.Generate(userID, model.RoleUser)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	return &http.Cookie{Name: cookies.AccessToken, Value: token}
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", response.Code, status, response.Body.String())
	}
	var decoded T
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode body %q: %v", response.Body.String(), err)
	}
	return decoded
}

func assertJSON(t *testing.T, got, want any) {
	t.Helper()
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("got %s, want %s", gotJSON, wantJSON)
	}
}

func (repository *fakeConversationRepository) GetOrCreateDirectConversation(
	_ context.Context, _, otherUserID int64,
) (*model.Conversation, error) {
	repository.startedWithUserIDs = append(repository.startedWithUserIDs, otherUserID)
	created := conversation.DirectConversation{
		ID:               40 + otherUserID,
		OtherParticipant: model.User{ID: otherUserID, FirstName: "New", LastName: "Person"},
	}
	repository.directConversations = append(repository.directConversations, created)
	return &model.Conversation{ID: created.ID}, nil
}

func (repository *fakeConversationRepository) GetDirectConversationBetween(
	_ context.Context, _, otherUserID int64,
) (*model.Conversation, error) {
	for _, directConversation := range repository.directConversations {
		if directConversation.OtherParticipant.ID == otherUserID {
			return &model.Conversation{ID: directConversation.ID}, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (repository *fakeConversationRepository) GetDirectConversation(
	_ context.Context, id, userID int64,
) (*conversation.DirectConversation, error) {
	if userID != parentID {
		return nil, gorm.ErrRecordNotFound
	}
	for _, directConversation := range repository.directConversations {
		if directConversation.ID == id {
			return &directConversation, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (repository *fakeConversationRepository) ListDirectConversations(
	_ context.Context, _ int64, search string,
) ([]conversation.DirectConversation, error) {
	repository.search = search
	return repository.directConversations, repository.err
}

func (repository *fakeConversationRepository) ListContacts(
	_ context.Context, _ int64, search string,
) ([]conversation.Contact, error) {
	repository.search = search
	return repository.contacts, repository.err
}

func (repository *fakeConversationRepository) IsContact(
	_ context.Context, _, otherUserID int64,
) (bool, error) {
	return repository.contactIDs[otherUserID], nil
}

func (repository *fakeConversationRepository) ListRoles(
	context.Context, []int64,
) (map[int64]conversation.Role, error) {
	return repository.roles, nil
}

func (repository *fakeConversationRepository) CountAllUnreadMessages(
	context.Context, int64,
) (int64, error) {
	return repository.allUnreadMessagesCount, repository.err
}
