package conversation

import (
	"context"
	"time"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type ConversationRepository interface {
	GetOrCreateClassConversation(ctx context.Context, classID int64) (*model.Conversation, error)
	GetOrCreateDirectConversation(
		ctx context.Context, userID, otherUserID int64,
	) (*model.Conversation, error)
	GetConversation(ctx context.Context, id int64) (*model.Conversation, error)
	GetClassConversationDetails(
		ctx context.Context, classID, userID int64,
	) (*ClassConversationDetails, error)
	GetDirectConversation(ctx context.Context, id, userID int64) (*DirectConversation, error)
	GetDirectConversationBetween(
		ctx context.Context, userID, otherUserID int64,
	) (*model.Conversation, error)
	ListDirectConversations(
		ctx context.Context, userID int64, search string,
	) ([]DirectConversation, error)
	ListContacts(ctx context.Context, userID int64, search string) ([]Contact, error)
	IsContact(ctx context.Context, userID, otherUserID int64) (bool, error)
	ListRoles(ctx context.Context, userIDs []int64) (map[int64]Role, error)
	CreateMessage(
		ctx context.Context, conversationID, senderID int64, body string,
	) (*model.Message, error)
	ListMessages(
		ctx context.Context, conversationID int64, cursor MessageCursor,
	) ([]model.Message, error)
	MarkConversationRead(ctx context.Context, conversationID, userID int64) error
	CountUnreadMessages(ctx context.Context, conversationID, userID int64) (int64, error)
	CountAllUnreadMessages(ctx context.Context, userID int64) (int64, error)
}

type MessageCursor struct {
	BeforeID int64
	AfterID  int64
}

type ClassConversationDetails struct {
	Class       model.Class
	ParentCount int64
}

type RoleName string

const (
	RoleAdmin     RoleName = "admin"
	RoleTreasurer RoleName = "treasurer"
	RoleParent    RoleName = "parent"
)

type Role struct {
	Name      RoleName
	ClassID   *int64
	ClassName string
	School    string
	ChildName string
}

type Contact struct {
	User model.User
	Role Role
}

type DirectConversation struct {
	ID               int64
	OtherParticipant model.User
	LastMessage      *model.Message
	UnreadCount      int64
	CreatedAt        time.Time
}

type conversationRepository struct {
	db *gorm.DB
}

func NewConversationRepository(db *gorm.DB) ConversationRepository {
	return &conversationRepository{db: db}
}
