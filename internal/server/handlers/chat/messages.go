package chat

import (
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

// pageParams reads limit, before and after from the query; it answers 400 itself when they are invalid.
func pageParams(ctx *gin.Context) (chat.MessagePage, bool) {
	page := chat.MessagePage{Limit: defaultLimit}
	for name, target := range map[string]*int64{"before": &page.Before, "after": &page.After} {
		if raw := ctx.Query(name); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 1 {
				handlers.Error(ctx, http.StatusBadRequest, name+" must be a message id")
				return page, false
			}
			*target = v
		}
	}
	if page.Before > 0 && page.After > 0 {
		handlers.Error(ctx, http.StatusBadRequest, "before and after cannot be used together")
		return page, false
	}
	if raw := ctx.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > maxLimit {
			handlers.Error(ctx, http.StatusBadRequest, "limit must be between 1 and 100")
			return page, false
		}
		page.Limit = v
	}
	return page, true
}

func (h *Handler) listMessages(ctx *gin.Context, userID, conversation int64) {
	page, ok := pageParams(ctx)
	if !ok {
		return
	}
	messages, err := h.chats.ListMessages(ctx.Request.Context(), conversation, page)
	if err != nil {
		handlers.InternalError(ctx, "list messages", err)
		return
	}
	resp := MessagesResponse{Messages: make([]MessageResponse, 0, len(messages))}
	for i := range messages {
		resp.Messages = append(resp.Messages, newMessageResponse(&messages[i], userID, h.store))
	}
	ctx.JSON(http.StatusOK, resp)
}

func (h *Handler) sendMessage(ctx *gin.Context, userID, conversation int64) {
	var req SendMessageRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	body, err := req.text()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	m, err := h.chats.CreateMessage(ctx.Request.Context(), conversation, userID, body)
	if err != nil {
		handlers.InternalError(ctx, "send message", err)
		return
	}
	ctx.JSON(http.StatusCreated, newMessageResponse(m, userID, h.store))
}

func (h *Handler) markRead(ctx *gin.Context, userID, conversation int64) {
	if err := h.chats.MarkRead(ctx.Request.Context(), conversation, userID); err != nil {
		handlers.InternalError(ctx, "mark conversation read", err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
