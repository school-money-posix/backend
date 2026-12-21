package chat

import (
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// @Summary List direct conversations
// @Description Newest activity first. q keeps conversations whose other person's name matches.
// @Tags chat
// @Param q query string false "Name of the other person"
// @Success 200 {object} ConversationsResponse
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /conversations [get]
func (h *Handler) ListConversations(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	found, err := h.chats.ListDirect(ctx.Request.Context(), userID, ctx.Query("q"))
	if err != nil {
		handlers.InternalError(ctx, "list conversations", err)
		return
	}
	resp, err := h.conversationResponses(ctx, userID, found)
	if err != nil {
		handlers.InternalError(ctx, "describe conversation participants", err)
		return
	}
	ctx.JSON(http.StatusOK, ConversationsResponse{Conversations: resp})
}

// @Summary Start a direct conversation
// @Description Returns the existing conversation with the user if there is one (200), otherwise creates it (201).
// @Description Parents and treasurers can start one with admins and with people in their classes; admins only with treasurers.
// @Tags chat
// @Param request body StartConversationRequest true "Who to write to"
// @Success 200,201 {object} ConversationResponse
// @Failure 400,401,403,500 {object} handlers.ErrorResponse
// @Router /conversations [post]
func (h *Handler) StartConversation(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req StartConversationRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if req.UserID == userID {
		handlers.Error(ctx, http.StatusBadRequest, "you cannot write to yourself")
		return
	}

	status := http.StatusOK
	existing, err := h.chats.FindDirect(ctx.Request.Context(), userID, req.UserID)
	var id int64
	switch {
	case err == nil:
		id = existing.ID
	case errors.Is(err, gorm.ErrRecordNotFound):
		allowed, err := h.chats.CanStartDirect(ctx.Request.Context(), userID, req.UserID)
		if err != nil {
			handlers.InternalError(ctx, "check who can be written to", err)
			return
		}
		if !allowed {
			handlers.Error(ctx, http.StatusForbidden, "you cannot start a conversation with this user")
			return
		}
		created, err := h.chats.DirectConversation(ctx.Request.Context(), userID, req.UserID)
		if err != nil {
			handlers.InternalError(ctx, "start conversation", err)
			return
		}
		id, status = created.ID, http.StatusCreated
	default:
		handlers.InternalError(ctx, "find conversation", err)
		return
	}

	d, err := h.chats.GetDirect(ctx.Request.Context(), id, userID)
	if err != nil {
		handlers.InternalError(ctx, "get conversation", err)
		return
	}
	resp, err := h.conversationResponses(ctx, userID, []chat.DirectConversation{*d})
	if err != nil {
		handlers.InternalError(ctx, "describe conversation participants", err)
		return
	}
	ctx.JSON(status, resp[0])
}

// @Summary Find people to write to
// @Description Who the user can start a conversation with, matched by name, class name or school.
// @Tags chat
// @Param q query string false "Name, class name or school"
// @Success 200 {object} CandidatesResponse
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /conversations/candidates [get]
func (h *Handler) ListCandidates(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	found, err := h.chats.Candidates(ctx.Request.Context(), userID, ctx.Query("q"))
	if err != nil {
		handlers.InternalError(ctx, "list candidates", err)
		return
	}
	resp := CandidatesResponse{Candidates: make([]ParticipantResponse, 0, len(found))}
	for i := range found {
		resp.Candidates = append(resp.Candidates, newParticipantResponse(&found[i].User, found[i].Context, h.store))
	}
	ctx.JSON(http.StatusOK, resp)
}

// @Summary Count unread messages
// @Description In direct conversations and in the chats of the user's classes, for a badge in the menu.
// @Tags chat
// @Success 200 {object} UnreadResponse
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /conversations/unread-count [get]
func (h *Handler) UnreadCount(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	unread, err := h.chats.TotalUnread(ctx.Request.Context(), userID)
	if err != nil {
		handlers.InternalError(ctx, "count unread messages", err)
		return
	}
	ctx.JSON(http.StatusOK, UnreadResponse{Unread: unread})
}

// @Summary List direct messages
// @Description Oldest first. Without before/after it is the latest page; before loads older messages, after loads newer ones.
// @Tags chat
// @Param id path int true "Conversation ID"
// @Param limit query int false "1-100, default 50"
// @Param before query int false "Message ID: only older messages"
// @Param after query int false "Message ID: only newer messages"
// @Success 200 {object} MessagesResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/messages [get]
func (h *Handler) ListConversationMessages(ctx *gin.Context) {
	userID, id, ok := h.participant(ctx)
	if !ok {
		return
	}
	h.listMessages(ctx, userID, id)
}

// @Summary Send a direct message
// @Description Both people in a conversation can always write to each other in it.
// @Tags chat
// @Param id path int true "Conversation ID"
// @Param request body SendMessageRequest true "Message"
// @Success 201 {object} MessageResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/messages [post]
func (h *Handler) SendConversationMessage(ctx *gin.Context) {
	userID, id, ok := h.participant(ctx)
	if !ok {
		return
	}
	h.sendMessage(ctx, userID, id)
}

// @Summary Mark a direct conversation as read
// @Tags chat
// @Param id path int true "Conversation ID"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/read [post]
func (h *Handler) ReadConversation(ctx *gin.Context) {
	userID, id, ok := h.participant(ctx)
	if !ok {
		return
	}
	h.markRead(ctx, userID, id)
}

// participant checks that the user is one of the two people in the conversation from the path.
func (h *Handler) participant(ctx *gin.Context) (userID, id int64, ok bool) {
	userID, ok = middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return 0, 0, false
	}
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, "conversation not found")
		return 0, 0, false
	}
	_, err = h.chats.GetDirect(ctx.Request.Context(), id, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "conversation not found")
		return 0, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get conversation", err)
		return 0, 0, false
	}
	return userID, id, true
}

func (h *Handler) conversationResponses(ctx *gin.Context, userID int64, found []chat.DirectConversation) ([]ConversationResponse, error) {
	others := make([]int64, len(found))
	for i, d := range found {
		others[i] = d.Other.ID
	}
	contexts, err := h.chats.DescribeUsers(ctx.Request.Context(), others)
	if err != nil {
		return nil, err
	}
	resp := make([]ConversationResponse, 0, len(found))
	for i := range found {
		d := &found[i]
		c := ConversationResponse{ID: d.ID, Participant: newParticipantResponse(&d.Other, contexts[d.Other.ID], h.store), Unread: d.Unread}
		if d.Last != nil {
			c.LastMessage = &LastMessageResponse{Body: d.Last.Body, CreatedAt: d.Last.CreatedAt, Mine: d.Last.SenderID == userID}
		}
		resp = append(resp, c)
	}
	return resp, nil
}
