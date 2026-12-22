package conversations

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/conversation"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type conversationRepository interface {
	GetOrCreateClassConversation(ctx context.Context, classID int64) (*model.Conversation, error)
	GetOrCreateDirectConversation(
		ctx context.Context, userID, otherUserID int64,
	) (*model.Conversation, error)
	GetClassConversationDetails(
		ctx context.Context, classID, userID int64,
	) (*conversation.ClassConversationDetails, error)
	GetDirectConversation(
		ctx context.Context, id, userID int64,
	) (*conversation.DirectConversation, error)
	GetDirectConversationBetween(
		ctx context.Context, userID, otherUserID int64,
	) (*model.Conversation, error)
	ListDirectConversations(
		ctx context.Context, userID int64, search string,
	) ([]conversation.DirectConversation, error)
	ListContacts(
		ctx context.Context, userID int64, search string,
	) ([]conversation.Contact, error)
	IsContact(ctx context.Context, userID, otherUserID int64) (bool, error)
	ListRoles(ctx context.Context, userIDs []int64) (map[int64]conversation.Role, error)
	CreateMessage(
		ctx context.Context, conversationID, senderID int64, body string,
	) (*model.Message, error)
	ListMessages(
		ctx context.Context, conversationID int64, cursor conversation.MessageCursor,
	) ([]model.Message, error)
	MarkConversationRead(ctx context.Context, conversationID, userID int64) error
	CountUnreadMessages(ctx context.Context, conversationID, userID int64) (int64, error)
	CountAllUnreadMessages(ctx context.Context, userID int64) (int64, error)
}

type Handler struct {
	repository conversationRepository
	store      storage.Storage
}

func NewHandler(repository conversationRepository, store storage.Storage) *Handler {
	return &Handler{repository: repository, store: store}
}

func (handler *Handler) RegisterRoutes(router *gin.RouterGroup) {
	classConversation := router.Group("/classes/:id/conversation")
	classConversation.GET("", handler.GetClassConversation)
	classConversation.GET("/messages", handler.ListClassMessages)
	classConversation.POST("/messages", handler.SendClassMessage)
	classConversation.POST("/read", handler.MarkClassConversationRead)

	directConversations := router.Group("/conversations")
	directConversations.GET("", handler.ListDirectConversations)
	directConversations.POST("", handler.StartDirectConversation)
	directConversations.GET("/contacts", handler.ListContacts)
	directConversations.GET("/unread-count", handler.CountUnreadMessages)
	directConversations.GET("/:id/messages", handler.ListDirectMessages)
	directConversations.POST("/:id/messages", handler.SendDirectMessage)
	directConversations.POST("/:id/read", handler.MarkDirectConversationRead)
}

// @Summary Class conversation details
// @Description Only for the treasurer and parents of children that joined the class.
// @Description Anyone else gets 404.
// @Tags conversations
// @Param id path int true "Class ID"
// @Success 200 {object} ClassConversationResponse
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/conversation [get]
func (handler *Handler) GetClassConversation(ctx *gin.Context) {
	userID, details, conversationID, ok := handler.requireClassConversationParticipant(ctx)
	if !ok {
		return
	}
	unreadCount, err := handler.repository.CountUnreadMessages(
		ctx.Request.Context(), conversationID, userID,
	)
	if err != nil {
		handlers.InternalError(ctx, "count unread messages of class conversation", err)
		return
	}
	ctx.JSON(http.StatusOK, ClassConversationResponse{
		ClassID:     details.Class.ID,
		ClassName:   details.Class.Name,
		School:      details.Class.School,
		Treasurer:   newUserResponse(&details.Class.Treasurer, handler.store),
		ParentCount: details.ParentCount,
		UnreadCount: unreadCount,
	})
}

// @Summary List class conversation messages
// @Description At most 50 messages, oldest first. Without before and after: the latest ones.
// @Description before gives the messages older than that message, after the newer ones.
// @Tags conversations
// @Param id path int true "Class ID"
// @Param before query int false "Message ID: only older messages"
// @Param after query int false "Message ID: only newer messages"
// @Success 200 {object} MessagesResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/conversation/messages [get]
func (handler *Handler) ListClassMessages(ctx *gin.Context) {
	userID, _, conversationID, ok := handler.requireClassConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.listMessages(ctx, userID, conversationID)
}

// @Summary Send a class conversation message
// @Tags conversations
// @Param id path int true "Class ID"
// @Param request body SendMessageRequest true "Message"
// @Success 201 {object} MessageResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/conversation/messages [post]
func (handler *Handler) SendClassMessage(ctx *gin.Context) {
	userID, _, conversationID, ok := handler.requireClassConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.sendMessage(ctx, userID, conversationID)
}

// @Summary Mark the class conversation as read
// @Tags conversations
// @Param id path int true "Class ID"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/conversation/read [post]
func (handler *Handler) MarkClassConversationRead(ctx *gin.Context) {
	userID, _, conversationID, ok := handler.requireClassConversationParticipant(ctx)
	if !ok {
		return
	}
	handler.markConversationRead(ctx, userID, conversationID)
}

func (handler *Handler) requireClassConversationParticipant(ctx *gin.Context) (
	userID int64,
	details *conversation.ClassConversationDetails,
	conversationID int64,
	ok bool,
) {
	userID, ok = middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return 0, nil, 0, false
	}
	classID, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, "class not found")
		return 0, nil, 0, false
	}
	details, err = handler.repository.GetClassConversationDetails(
		ctx.Request.Context(), classID, userID,
	)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "class not found")
		return 0, nil, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get class conversation details", err)
		return 0, nil, 0, false
	}
	classConversation, err := handler.repository.GetOrCreateClassConversation(
		ctx.Request.Context(), classID,
	)
	if err != nil {
		handlers.InternalError(ctx, "get class conversation", err)
		return 0, nil, 0, false
	}
	return userID, details, classConversation.ID, true
}
