package conversations

import (
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// @Summary List direct conversations
// @Description Newest activity first.
// @Description search keeps the conversations whose other participant's name matches.
// @Tags conversations
// @Param search query string false "Name of the other participant"
// @Success 200 {object} DirectConversationsResponse
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /conversations [get]
func (handler *Handler) ListDirectConversations(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	directConversations, err := handler.repository.ListDirectConversations(
		ctx.Request.Context(), userID, ctx.Query("search"),
	)
	if err != nil {
		handlers.InternalError(ctx, "list direct conversations", err)
		return
	}
	responses, err := handler.newDirectConversationResponses(ctx, userID, directConversations)
	if err != nil {
		handlers.InternalError(ctx, "list roles of other participants", err)
		return
	}
	ctx.JSON(http.StatusOK, DirectConversationsResponse{Conversations: responses})
}

// @Summary Start a direct conversation
// @Description Returns the existing conversation with the user (200), otherwise creates it (201).
// @Description Only a contact can be written to first: parents and treasurers can start one
// @Description with admins and with the treasurer and parents of their classes,
// @Description admins only with treasurers.
// @Tags conversations
// @Param request body StartDirectConversationRequest true "Who to write to"
// @Success 200,201 {object} DirectConversationResponse
// @Failure 400,401,403,500 {object} handlers.ErrorResponse
// @Router /conversations [post]
func (handler *Handler) StartDirectConversation(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	var request StartDirectConversationRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if request.UserID == userID {
		handlers.Error(ctx, http.StatusBadRequest, "you cannot write to yourself")
		return
	}

	status := http.StatusOK
	existing, err := handler.repository.GetDirectConversationBetween(
		ctx.Request.Context(), userID, request.UserID,
	)
	var conversationID int64
	switch {
	case err == nil:
		conversationID = existing.ID
	case errors.Is(err, gorm.ErrRecordNotFound):
		isContact, err := handler.repository.IsContact(
			ctx.Request.Context(), userID, request.UserID,
		)
		if err != nil {
			handlers.InternalError(ctx, "check if user is a contact", err)
			return
		}
		if !isContact {
			handlers.Error(
				ctx, http.StatusForbidden, "you cannot start a conversation with this user",
			)
			return
		}
		created, err := handler.repository.GetOrCreateDirectConversation(
			ctx.Request.Context(), userID, request.UserID,
		)
		if err != nil {
			handlers.InternalError(ctx, "start direct conversation", err)
			return
		}
		conversationID, status = created.ID, http.StatusCreated
	default:
		handlers.InternalError(ctx, "get direct conversation", err)
		return
	}

	directConversation, err := handler.repository.GetDirectConversation(
		ctx.Request.Context(), conversationID, userID,
	)
	if err != nil {
		handlers.InternalError(ctx, "get direct conversation", err)
		return
	}
	directConversations := []conversation.DirectConversation{*directConversation}
	responses, err := handler.newDirectConversationResponses(ctx, userID, directConversations)
	if err != nil {
		handlers.InternalError(ctx, "list roles of other participants", err)
		return
	}
	ctx.JSON(status, responses[0])
}

// @Summary List contacts
// @Description Users the current user can start a direct conversation with.
// @Description search matches their name, class name or school.
// @Tags conversations
// @Param search query string false "Name, class name or school"
// @Success 200 {object} ContactsResponse
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /conversations/contacts [get]
func (handler *Handler) ListContacts(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	contacts, err := handler.repository.ListContacts(
		ctx.Request.Context(), userID, ctx.Query("search"),
	)
	if err != nil {
		handlers.InternalError(ctx, "list contacts", err)
		return
	}
	response := ContactsResponse{Contacts: make([]UserWithRoleResponse, 0, len(contacts))}
	for i := range contacts {
		contact := &contacts[i]
		contactResponse := newUserWithRoleResponse(&contact.User, contact.Role, handler.store)
		response.Contacts = append(response.Contacts, contactResponse)
	}
	ctx.JSON(http.StatusOK, response)
}

// @Summary Count unread messages
// @Description In direct conversations and in the conversations of the user's classes,
// @Description for a badge in the menu.
// @Tags conversations
// @Success 200 {object} UnreadCountResponse
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /conversations/unread-count [get]
func (handler *Handler) CountUnreadMessages(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	unreadCount, err := handler.repository.CountAllUnreadMessages(ctx.Request.Context(), userID)
	if err != nil {
		handlers.InternalError(ctx, "count unread messages", err)
		return
	}
	ctx.JSON(http.StatusOK, UnreadCountResponse{UnreadCount: unreadCount})
}

// @Summary List direct conversation messages
// @Description At most 50 messages, oldest first. Without before and after: the latest ones.
// @Description before gives the messages older than that message, after the newer ones.
// @Tags conversations
// @Param id path int true "Conversation ID"
// @Param before query int false "Message ID: only older messages"
// @Param after query int false "Message ID: only newer messages"
// @Success 200 {object} MessagesResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/messages [get]
func (handler *Handler) ListDirectMessages(ctx *gin.Context) {
	userID, conversationID, ok := handler.requireDirectConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.listMessages(ctx, userID, conversationID)
}

// @Summary Send a direct conversation message
// @Description Both participants of a conversation can always write to each other in it.
// @Tags conversations
// @Param id path int true "Conversation ID"
// @Param request body SendMessageRequest true "Message"
// @Success 201 {object} MessageResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/messages [post]
func (handler *Handler) SendDirectMessage(ctx *gin.Context) {
	userID, conversationID, ok := handler.requireDirectConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.sendMessage(ctx, userID, conversationID)
}

// @Summary Mark a direct conversation as read
// @Tags conversations
// @Param id path int true "Conversation ID"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/read [post]
func (handler *Handler) MarkDirectConversationRead(ctx *gin.Context) {
	userID, conversationID, ok := handler.requireDirectConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.markConversationRead(ctx, userID, conversationID)
}

// @Summary Open a direct conversation messages socket
// @Description WebSocket that sends each new message of the conversation as a MessageResponse.
// @Description The client keeps it open by sending anything at least every 90 seconds.
// @Description A page whose origin is not the frontend's gets 403.
// @Tags conversations
// @Param id path int true "Conversation ID"
// @Success 101
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/messages/socket [get]
func (handler *Handler) OpenDirectMessagesSocket(ctx *gin.Context) {
	userID, conversationID, ok := handler.requireDirectConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.serveMessagesSocket(ctx, userID, conversationID)
}

// @Summary Open a direct conversation unread count socket
// @Description WebSocket that sends the user's unread count of the conversation
// @Description as an UnreadCountResponse: once when it opens, then after each message
// @Description from the other participant and each time the user marks the conversation as read.
// @Description The client keeps it open by sending anything at least every 90 seconds.
// @Description A page whose origin is not the frontend's gets 403.
// @Tags conversations
// @Param id path int true "Conversation ID"
// @Success 101
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /conversations/{id}/unread-count/socket [get]
func (handler *Handler) OpenDirectUnreadCountSocket(ctx *gin.Context) {
	userID, conversationID, ok := handler.requireDirectConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.serveUnreadCountSocket(ctx, userID, conversationID)
}

func (handler *Handler) requireDirectConversationParticipant(
	ctx *gin.Context,
) (userID, conversationID int64, ok bool) {
	userID, ok = middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return 0, 0, false
	}
	conversationID, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, "conversation not found")
		return 0, 0, false
	}
	_, err = handler.repository.GetDirectConversation(ctx.Request.Context(), conversationID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "conversation not found")
		return 0, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get direct conversation", err)
		return 0, 0, false
	}
	return userID, conversationID, true
}

func (handler *Handler) newDirectConversationResponses(
	ctx *gin.Context, userID int64, directConversations []conversation.DirectConversation,
) ([]DirectConversationResponse, error) {
	otherParticipantIDs := make([]int64, len(directConversations))
	for i, directConversation := range directConversations {
		otherParticipantIDs[i] = directConversation.OtherParticipant.ID
	}
	roles, err := handler.repository.ListRoles(ctx.Request.Context(), otherParticipantIDs)
	if err != nil {
		return nil, err
	}
	responses := make([]DirectConversationResponse, 0, len(directConversations))
	for i := range directConversations {
		directConversation := &directConversations[i]
		otherParticipant := &directConversation.OtherParticipant
		otherParticipantRole := roles[otherParticipant.ID]
		response := DirectConversationResponse{
			ID: directConversation.ID,
			OtherParticipant: newUserWithRoleResponse(
				otherParticipant, otherParticipantRole, handler.store,
			),
			UnreadCount: directConversation.UnreadCount,
		}
		if lastMessage := directConversation.LastMessage; lastMessage != nil {
			response.LastMessage = &LastMessageResponse{
				Body:      lastMessage.Body,
				CreatedAt: lastMessage.CreatedAt,
				Mine:      lastMessage.SenderID == userID,
			}
		}
		responses = append(responses, response)
	}
	return responses, nil
}
