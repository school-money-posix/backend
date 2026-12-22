package memory

import (
	"context"
	"sync"

	"school-money-posix/backend/internal/pubsub"
)

const eventQueueSize = 32

type PubSub struct {
	mutex       sync.RWMutex
	subscribers map[int64]map[chan pubsub.Event]struct{}
}

func NewPubSub() *PubSub {
	return &PubSub{subscribers: map[int64]map[chan pubsub.Event]struct{}{}}
}

func (pubSub *PubSub) Subscribe(
	_ context.Context, conversationID int64,
) (<-chan pubsub.Event, func(), error) {
	events := make(chan pubsub.Event, eventQueueSize)
	pubSub.mutex.Lock()
	defer pubSub.mutex.Unlock()
	if pubSub.subscribers[conversationID] == nil {
		pubSub.subscribers[conversationID] = map[chan pubsub.Event]struct{}{}
	}
	pubSub.subscribers[conversationID][events] = struct{}{}
	unsubscribe := func() {
		pubSub.unsubscribe(conversationID, events)
	}
	return events, unsubscribe, nil
}

func (pubSub *PubSub) Publish(_ context.Context, conversationID int64, event pubsub.Event) error {
	var fullQueues []chan pubsub.Event
	pubSub.mutex.RLock()
	for events := range pubSub.subscribers[conversationID] {
		select {
		case events <- event:
		default:
			fullQueues = append(fullQueues, events)
		}
	}
	pubSub.mutex.RUnlock()
	for _, events := range fullQueues {
		pubSub.unsubscribe(conversationID, events)
	}
	return nil
}

func (pubSub *PubSub) unsubscribe(conversationID int64, events chan pubsub.Event) {
	pubSub.mutex.Lock()
	defer pubSub.mutex.Unlock()
	conversationSubscribers := pubSub.subscribers[conversationID]
	if _, subscribed := conversationSubscribers[events]; !subscribed {
		return
	}
	delete(conversationSubscribers, events)
	if len(conversationSubscribers) == 0 {
		delete(pubSub.subscribers, conversationID)
	}
	close(events)
}
