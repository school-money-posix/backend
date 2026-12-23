package pubsub

import (
	"context"

	"school-money-posix/backend/internal/model"
)

type EventKind string

const (
	EventKindMessageSent      EventKind = "message_sent"
	EventKindConversationRead EventKind = "conversation_read"
)

type Event struct {
	Kind     EventKind
	Message  *model.Message
	ReaderID int64
}

type PubSub interface {
	Subscribe(
		ctx context.Context, conversationID int64,
	) (events <-chan Event, unsubscribe func(), err error)
	Publish(ctx context.Context, conversationID int64, event Event) error
}
