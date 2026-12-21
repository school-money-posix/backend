package chat

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/chat"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type chatStore interface {
	ClassChat(ctx context.Context, classID, userID int64) (*chat.ClassChat, error)
	ClassConversation(ctx context.Context, classID int64) (*model.Conversation, error)
	DirectConversation(ctx context.Context, userID, otherID int64) (*model.Conversation, error)
	FindDirect(ctx context.Context, userID, otherID int64) (*model.Conversation, error)
	GetDirect(ctx context.Context, id, userID int64) (*chat.DirectConversation, error)
	ListDirect(ctx context.Context, userID int64, query string) ([]chat.DirectConversation, error)
	Candidates(ctx context.Context, userID int64, query string) ([]chat.Candidate, error)
	CanStartDirect(ctx context.Context, userID, otherID int64) (bool, error)
	DescribeUsers(ctx context.Context, userIDs []int64) (map[int64]chat.Context, error)
	TotalUnread(ctx context.Context, userID int64) (int64, error)
	CreateMessage(ctx context.Context, conversationID, senderID int64, body string) (*model.Message, error)
	ListMessages(ctx context.Context, conversationID int64, page chat.MessagePage) ([]model.Message, error)
	MarkRead(ctx context.Context, conversationID, userID int64) error
	Unread(ctx context.Context, conversationID, userID int64) (int64, error)
}

type Handler struct {
	chats chatStore
	store storage.Storage
}

func NewHandler(chats chatStore, store storage.Storage) *Handler {
	return &Handler{chats: chats, store: store}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group("/classes/:id/chat")
	g.GET("", h.GetClassChat)
	g.GET("/messages", h.ListClassMessages)
	g.POST("/messages", h.SendClassMessage)
	g.POST("/read", h.ReadClassChat)

	c := r.Group("/conversations")
	c.GET("", h.ListConversations)
	c.POST("", h.StartConversation)
	c.GET("/candidates", h.ListCandidates)
	c.GET("/unread-count", h.UnreadCount)
	c.GET("/:id/messages", h.ListConversationMessages)
	c.POST("/:id/messages", h.SendConversationMessage)
	c.POST("/:id/read", h.ReadConversation)
}

// @Summary Class chat header
// @Description Only for the treasurer and parents of children that joined the class; anyone else gets 404.
// @Tags chat
// @Param id path int true "Class ID"
// @Success 200 {object} ClassChatResponse
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/chat [get]
func (h *Handler) GetClassChat(ctx *gin.Context) {
	userID, class, conversation, ok := h.classConversation(ctx)
	if !ok {
		return
	}
	unread, err := h.chats.Unread(ctx.Request.Context(), conversation, userID)
	if err != nil {
		handlers.InternalError(ctx, "count unread class messages", err)
		return
	}
	ctx.JSON(http.StatusOK, ClassChatResponse{
		ClassID:     class.Class.ID,
		Name:        class.Class.Name,
		School:      class.Class.School,
		Treasurer:   newPersonResponse(&class.Class.Treasurer, h.store),
		ParentCount: class.ParentCount,
		Unread:      unread,
	})
}

// @Summary List class chat messages
// @Description Oldest first. Without before/after it is the latest page; before loads older messages, after loads newer ones.
// @Tags chat
// @Param id path int true "Class ID"
// @Param limit query int false "1-100, default 50"
// @Param before query int false "Message ID: only older messages"
// @Param after query int false "Message ID: only newer messages"
// @Success 200 {object} MessagesResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/chat/messages [get]
func (h *Handler) ListClassMessages(ctx *gin.Context) {
	userID, _, conversation, ok := h.classConversation(ctx)
	if !ok {
		return
	}
	h.listMessages(ctx, userID, conversation)
}

// @Summary Send a class chat message
// @Tags chat
// @Param id path int true "Class ID"
// @Param request body SendMessageRequest true "Message"
// @Success 201 {object} MessageResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/chat/messages [post]
func (h *Handler) SendClassMessage(ctx *gin.Context) {
	userID, _, conversation, ok := h.classConversation(ctx)
	if !ok {
		return
	}
	h.sendMessage(ctx, userID, conversation)
}

// @Summary Mark the class chat as read
// @Tags chat
// @Param id path int true "Class ID"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /classes/{id}/chat/read [post]
func (h *Handler) ReadClassChat(ctx *gin.Context) {
	userID, _, conversation, ok := h.classConversation(ctx)
	if !ok {
		return
	}
	h.markRead(ctx, userID, conversation)
}

// classConversation checks that the user is in the class chat and returns its conversation, creating it on first use.
func (h *Handler) classConversation(ctx *gin.Context) (userID int64, class *chat.ClassChat, conversation int64, ok bool) {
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
	class, err = h.chats.ClassChat(ctx.Request.Context(), classID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "class not found")
		return 0, nil, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get class chat", err)
		return 0, nil, 0, false
	}
	c, err := h.chats.ClassConversation(ctx.Request.Context(), classID)
	if err != nil {
		handlers.InternalError(ctx, "get class conversation", err)
		return 0, nil, 0, false
	}
	return userID, class, c.ID, true
}
