package chat

import (
	"context"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

type ChatRepository interface {
	ClassChat(ctx context.Context, classID, userID int64) (*ClassChat, error)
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

type chatRepository struct {
	db *gorm.DB
}

func NewChatRepository(db *gorm.DB) ChatRepository {
	return &chatRepository{db: db}
}
