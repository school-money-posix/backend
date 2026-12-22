package conversations

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/pubsub"
	"school-money-posix/backend/internal/pubsub/memory"

	"github.com/gorilla/websocket"
)

const (
	classConversationID  = int64(9)
	directConversationID = int64(20)
	socketReadTimeout    = 2 * time.Second
)

var socketPaths = []string{
	"/classes/5/conversation/messages/socket",
	"/classes/5/conversation/unread-count/socket",
	"/conversations/20/messages/socket",
	"/conversations/20/unread-count/socket",
}

type recordingPubSub struct {
	*memory.PubSub
	unsubscribedConversationIDs chan int64
}

func (recording *recordingPubSub) Subscribe(
	ctx context.Context, conversationID int64,
) (<-chan pubsub.Event, func(), error) {
	events, unsubscribe, err := recording.PubSub.Subscribe(ctx, conversationID)
	if err != nil {
		return nil, nil, err
	}
	unsubscribeAndRecord := func() {
		unsubscribe()
		recording.unsubscribedConversationIDs <- conversationID
	}
	return events, unsubscribeAndRecord, nil
}

type socketTest struct {
	server     *httptest.Server
	repository *fakeConversationRepository
	pubSub     *recordingPubSub
}

func newSocketTest(t *testing.T) socketTest {
	repository := newFakeConversationRepository()
	withParentConversations(repository)
	pubSub := &recordingPubSub{
		PubSub:                      memory.NewPubSub(),
		unsubscribedConversationIDs: make(chan int64, 16),
	}
	server := httptest.NewServer(newRouter(repository, pubSub))
	t.Cleanup(server.Close)
	return socketTest{server: server, repository: repository, pubSub: pubSub}
}

func (test socketTest) dial(
	t *testing.T, path string, userID int64, origin string,
) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	if userID != 0 {
		header.Set("Cookie", accessTokenCookie(t, userID).String())
	}
	url := "ws" + strings.TrimPrefix(test.server.URL, "http") + path
	return websocket.DefaultDialer.Dial(url, header)
}

func (test socketTest) open(t *testing.T, path string, userID int64) *websocket.Conn {
	t.Helper()
	connection, _, err := test.dial(t, path, userID, frontendOrigin)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() {
		connection.Close()
	})
	return connection
}

func (test socketTest) publish(t *testing.T, conversationID int64, event pubsub.Event) {
	t.Helper()
	if err := test.pubSub.Publish(t.Context(), conversationID, event); err != nil {
		t.Fatalf("Publish: %v", err)
	}
}

func (test socketTest) waitForUnsubscribe(t *testing.T, wantConversationID int64) {
	t.Helper()
	select {
	case conversationID := <-test.pubSub.unsubscribedConversationIDs:
		if conversationID != wantConversationID {
			t.Fatalf("unsubscribed from %d, want %d", conversationID, wantConversationID)
		}
	case <-time.After(socketReadTimeout):
		t.Fatalf("no unsubscribe from conversation %d", wantConversationID)
	}
}

func receive[T any](t *testing.T, connection *websocket.Conn) T {
	t.Helper()
	if err := connection.SetReadDeadline(time.Now().Add(socketReadTimeout)); err != nil {
		t.Fatal(err)
	}
	var payload T
	if err := connection.ReadJSON(&payload); err != nil {
		t.Fatalf("read from socket: %v", err)
	}
	return payload
}

func messageSent(messageID, senderID int64) pubsub.Event {
	return pubsub.Event{
		Kind: pubsub.EventKindMessageSent,
		Message: &model.Message{
			ID:        messageID,
			SenderID:  senderID,
			Body:      "hello",
			CreatedAt: sentAt,
			Sender:    model.User{ID: senderID, FirstName: "Oliver", LastName: "Nash"},
		},
	}
}

func conversationRead(readerID int64) pubsub.Event {
	return pubsub.Event{Kind: pubsub.EventKindConversationRead, ReaderID: readerID}
}

func assertHandshakeStatus(t *testing.T, response *http.Response, err error, wantStatus int) {
	t.Helper()
	if !errors.Is(err, websocket.ErrBadHandshake) || response == nil {
		t.Fatalf("error = %v, want a refused handshake", err)
	}
	if response.StatusCode != wantStatus {
		t.Fatalf("status = %d, want %d", response.StatusCode, wantStatus)
	}
}

func TestSocketsAreOnlyForParticipants(t *testing.T) {
	test := newSocketTest(t)
	for _, path := range socketPaths {
		t.Run(path, func(t *testing.T) {
			_, response, err := test.dial(t, path, otherParentID, frontendOrigin)
			assertHandshakeStatus(t, response, err, http.StatusNotFound)
			_, response, err = test.dial(t, path, 0, frontendOrigin)
			assertHandshakeStatus(t, response, err, http.StatusUnauthorized)
		})
	}
}

func TestSocketRefusesPagesFromOtherOrigins(t *testing.T) {
	test := newSocketTest(t)
	path := "/conversations/20/messages/socket"

	_, response, err := test.dial(t, path, parentID, "https://other.example")
	assertHandshakeStatus(t, response, err, http.StatusForbidden)
	test.waitForUnsubscribe(t, directConversationID)

	connection, _, err := test.dial(t, path, parentID, "")
	if err != nil {
		t.Fatalf("open without an origin: %v", err)
	}
	connection.Close()
}

func TestMessagesSocketSendsNewMessages(t *testing.T) {
	test := newSocketTest(t)
	connection := test.open(t, "/classes/5/conversation/messages/socket", treasurerID)

	test.publish(t, classConversationID, messageSent(7, parentID))
	got := receive[MessageResponse](t, connection)
	want := MessageResponse{
		ID:        7,
		Body:      "hello",
		CreatedAt: sentAt,
		Sender:    UserResponse{ID: parentID, FirstName: "Oliver", LastName: "Nash"},
		Mine:      false,
	}
	assertJSON(t, got, want)

	test.publish(t, classConversationID, conversationRead(parentID))
	test.publish(t, classConversationID, messageSent(8, treasurerID))
	got = receive[MessageResponse](t, connection)
	if got.ID != 8 || !got.Mine {
		t.Fatalf("got %+v, want the treasurer's own message 8 right after message 7", got)
	}
}

func TestUnreadCountSocketSendsTheUsersCount(t *testing.T) {
	test := newSocketTest(t)
	test.repository.unreadCount.Store(2)
	connection := test.open(t, "/conversations/20/unread-count/socket", parentID)
	if got := receive[UnreadCountResponse](t, connection); got.UnreadCount != 2 {
		t.Fatalf("unread count on open = %d, want 2", got.UnreadCount)
	}

	test.repository.unreadCount.Store(3)
	test.publish(t, directConversationID, messageSent(7, treasurerID))
	if got := receive[UnreadCountResponse](t, connection); got.UnreadCount != 3 {
		t.Fatalf("unread count after the treasurer's message = %d, want 3", got.UnreadCount)
	}

	test.publish(t, directConversationID, messageSent(8, parentID))
	test.publish(t, directConversationID, conversationRead(treasurerID))
	test.repository.unreadCount.Store(0)
	test.publish(t, directConversationID, conversationRead(parentID))
	if got := receive[UnreadCountResponse](t, connection); got.UnreadCount != 0 {
		t.Fatalf("unread count after reading = %d, want 0", got.UnreadCount)
	}
	if requests := test.repository.unreadCountRequests.Load(); requests != 3 {
		t.Fatalf("counted %d times, want 3: on open, after the message and after reading",
			requests)
	}
}

func TestClosingTheSocketUnsubscribes(t *testing.T) {
	test := newSocketTest(t)
	connection := test.open(t, "/conversations/20/messages/socket", parentID)
	connection.Close()
	test.waitForUnsubscribe(t, directConversationID)
}
