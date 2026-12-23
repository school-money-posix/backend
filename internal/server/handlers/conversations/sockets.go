package conversations

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"school-money-posix/backend/internal/pubsub"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	keepAliveTimeout   = 90 * time.Second
	maxKeepAliveSize   = 512
	socketWriteTimeout = 10 * time.Second
)

type socket struct {
	connection  *websocket.Conn
	events      <-chan pubsub.Event
	unsubscribe func()
}

func newUpgrader(frontendOrigin string) websocket.Upgrader {
	return websocket.Upgrader{
		CheckOrigin: func(request *http.Request) bool {
			origin := request.Header.Get("Origin")
			return origin == "" || origin == frontendOrigin
		},
	}
}

func (handler *Handler) serveMessagesSocket(ctx *gin.Context, userID, conversationID int64) {
	socket, ok := handler.openSocket(ctx, conversationID)
	if !ok {
		return
	}
	go handler.writeMessages(socket, userID)
	socket.readKeepAlives()
}

func (handler *Handler) serveUnreadCountSocket(ctx *gin.Context, userID, conversationID int64) {
	socket, ok := handler.openSocket(ctx, conversationID)
	if !ok {
		return
	}
	go handler.writeUnreadCounts(ctx.Request.Context(), socket, userID, conversationID)
	socket.readKeepAlives()
}

func (handler *Handler) openSocket(ctx *gin.Context, conversationID int64) (*socket, bool) {
	events, unsubscribe, err := handler.pubSub.Subscribe(ctx.Request.Context(), conversationID)
	if err != nil {
		handlers.InternalError(ctx, "subscribe to conversation", err)
		return nil, false
	}
	connection, err := handler.upgrader.Upgrade(ctx.Writer, ctx.Request, nil)
	if err != nil {
		unsubscribe()
		return nil, false
	}
	return &socket{connection: connection, events: events, unsubscribe: unsubscribe}, true
}

func (socket *socket) readKeepAlives() {
	defer socket.connection.Close()
	defer socket.unsubscribe()
	socket.connection.SetReadLimit(maxKeepAliveSize)
	for {
		err := socket.connection.SetReadDeadline(time.Now().Add(keepAliveTimeout))
		if err != nil {
			return
		}
		if _, _, err := socket.connection.ReadMessage(); err != nil {
			return
		}
	}
}

func (socket *socket) writeJSON(payload any) error {
	err := socket.connection.SetWriteDeadline(time.Now().Add(socketWriteTimeout))
	if err != nil {
		return err
	}
	return socket.connection.WriteJSON(payload)
}

func (handler *Handler) writeMessages(socket *socket, userID int64) {
	defer socket.connection.Close()
	for event := range socket.events {
		if event.Kind != pubsub.EventKindMessageSent {
			continue
		}
		response := newMessageResponse(event.Message, userID, handler.store)
		if err := socket.writeJSON(response); err != nil {
			return
		}
	}
}

func (handler *Handler) writeUnreadCounts(
	ctx context.Context, socket *socket, userID, conversationID int64,
) {
	defer socket.connection.Close()
	if err := handler.writeUnreadCount(ctx, socket, userID, conversationID); err != nil {
		return
	}
	for event := range socket.events {
		if !changesUnreadCount(event, userID) {
			continue
		}
		if err := handler.writeUnreadCount(ctx, socket, userID, conversationID); err != nil {
			return
		}
	}
}

func (handler *Handler) writeUnreadCount(
	ctx context.Context, socket *socket, userID, conversationID int64,
) error {
	unreadCount, err := handler.repository.CountUnreadMessages(ctx, conversationID, userID)
	if err != nil {
		if ctx.Err() == nil {
			slog.ErrorContext(ctx, "count unread messages for socket", "error", err)
		}
		return err
	}
	return socket.writeJSON(UnreadCountResponse{UnreadCount: unreadCount})
}

func changesUnreadCount(event pubsub.Event, userID int64) bool {
	switch event.Kind {
	case pubsub.EventKindMessageSent:
		return event.Message.SenderID != userID
	case pubsub.EventKindConversationRead:
		return event.ReaderID == userID
	default:
		return false
	}
}
