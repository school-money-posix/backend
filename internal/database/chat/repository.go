package chat

import (
	"context"
	"time"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type ChatRepository interface {
	ClassChat(ctx context.Context, classID, userID int64) (*ClassChat, error)
	Candidates(ctx context.Context, userID int64, query string) ([]Candidate, error)
	CanStartDirect(ctx context.Context, userID, otherID int64) (bool, error)
	DescribeUsers(ctx context.Context, userIDs []int64) (map[int64]Context, error)
	ListDirect(ctx context.Context, userID int64, query string) ([]DirectConversation, error)
	FindDirect(ctx context.Context, userID, otherID int64) (*model.Conversation, error)
	GetDirect(ctx context.Context, id, userID int64) (*DirectConversation, error)
	TotalUnread(ctx context.Context, userID int64) (int64, error)
	ClassConversation(ctx context.Context, classID int64) (*model.Conversation, error)
	DirectConversation(ctx context.Context, userID, otherID int64) (*model.Conversation, error)
	GetConversation(ctx context.Context, id int64) (*model.Conversation, error)
	CreateMessage(ctx context.Context, conversationID, senderID int64, body string) (*model.Message, error)
	ListMessages(ctx context.Context, conversationID int64, page MessagePage) ([]model.Message, error)
	MarkRead(ctx context.Context, conversationID, userID int64) error
	Unread(ctx context.Context, conversationID, userID int64) (int64, error)
}

// MessagePage selects messages of a conversation, always returned oldest first.
// With neither Before nor After it is the latest Limit messages; with Before it is the Limit messages
// right before that message; with After it is the first Limit messages after that message.
type MessagePage struct {
	Limit  int
	Before int64
	After  int64
}

// ClassChat is what a member of a class chat sees about it: the class, its treasurer and how many parents are in it.
type ClassChat struct {
	Class       model.Class
	ParentCount int64
}

type Role string

const (
	RoleAdmin     Role = "admin"
	RoleTreasurer Role = "treasurer"
	RoleParent    Role = "parent"
)

// Context says who a person is to the user looking at them: an admin, the treasurer of a class or a parent in it.
type Context struct {
	Role      Role
	ClassID   *int64
	ClassName string
	School    string
	ChildName string
}

type Candidate struct {
	User    model.User
	Context Context
}

// DirectConversation is a private conversation as one of its two participants sees it.
type DirectConversation struct {
	ID        int64
	Other     model.User
	Last      *model.Message
	Unread    int64
	CreatedAt time.Time
}

type chatRepository struct {
	db *gorm.DB
}

func NewChatRepository(db *gorm.DB) ChatRepository {
	return &chatRepository{db: db}
}
