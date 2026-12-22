package conversations

import (
	"log/slog"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/pubsub"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

func parseMessageCursor(ctx *gin.Context) (conversation.MessageCursor, bool) {
	beforeID, ok := parseMessageID(ctx, "before")
	if !ok {
		return conversation.MessageCursor{}, false
	}
	afterID, ok := parseMessageID(ctx, "after")
	if !ok {
		return conversation.MessageCursor{}, false
	}
	if beforeID > 0 && afterID > 0 {
		handlers.Error(ctx, http.StatusBadRequest, "before and after cannot be used together")
		return conversation.MessageCursor{}, false
	}
	return conversation.MessageCursor{BeforeID: beforeID, AfterID: afterID}, true
}

func parseMessageID(ctx *gin.Context, parameter string) (int64, bool) {
	rawValue := ctx.Query(parameter)
	if rawValue == "" {
		return 0, true
	}
	messageID, err := strconv.ParseInt(rawValue, 10, 64)
	if err != nil || messageID < 1 {
		handlers.Error(ctx, http.StatusBadRequest, parameter+" must be a message id")
		return 0, false
	}
	return messageID, true
}

func (handler *Handler) listMessages(ctx *gin.Context, userID, conversationID int64) {
	cursor, ok := parseMessageCursor(ctx)
	if !ok {
		return
	}
	messages, err := handler.repository.ListMessages(ctx.Request.Context(), conversationID, cursor)
	if err != nil {
		handlers.InternalError(ctx, "list messages", err)
		return
	}
	response := MessagesResponse{Messages: make([]MessageResponse, 0, len(messages))}
	for i := range messages {
		messageResponse := newMessageResponse(&messages[i], userID, handler.store)
		response.Messages = append(response.Messages, messageResponse)
	}
	ctx.JSON(http.StatusOK, response)
}

func (handler *Handler) sendMessage(ctx *gin.Context, userID, conversationID int64) {
	var request SendMessageRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	body, err := request.trimmedBody()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	message, err := handler.repository.CreateMessage(
		ctx.Request.Context(), conversationID, userID, body,
	)
	if err != nil {
		handlers.InternalError(ctx, "send message", err)
		return
	}
	event := pubsub.Event{Kind: pubsub.EventKindMessageSent, Message: message}
	handler.publish(ctx, conversationID, event)
	ctx.JSON(http.StatusCreated, newMessageResponse(message, userID, handler.store))
}

func (handler *Handler) markConversationRead(ctx *gin.Context, userID, conversationID int64) {
	err := handler.repository.MarkConversationRead(ctx.Request.Context(), conversationID, userID)
	if err != nil {
		handlers.InternalError(ctx, "mark conversation read", err)
		return
	}
	event := pubsub.Event{Kind: pubsub.EventKindConversationRead, ReaderID: userID}
	handler.publish(ctx, conversationID, event)
	ctx.Status(http.StatusNoContent)
}

func (handler *Handler) publish(ctx *gin.Context, conversationID int64, event pubsub.Event) {
	err := handler.pubSub.Publish(ctx.Request.Context(), conversationID, event)
	if err != nil {
		slog.ErrorContext(
			ctx.Request.Context(), "publish conversation event", "kind", event.Kind, "error", err,
		)
	}
}
