package memory

import (
	"sync"
	"testing"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/pubsub"
)

func messageSent(messageID int64) pubsub.Event {
	return pubsub.Event{Kind: pubsub.EventKindMessageSent, Message: &model.Message{ID: messageID}}
}

func subscribe(t *testing.T, pubSub *PubSub, conversationID int64) (<-chan pubsub.Event, func()) {
	t.Helper()
	events, unsubscribe, err := pubSub.Subscribe(t.Context(), conversationID)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	return events, unsubscribe
}

func publish(t *testing.T, pubSub *PubSub, conversationID int64, event pubsub.Event) {
	t.Helper()
	if err := pubSub.Publish(t.Context(), conversationID, event); err != nil {
		t.Fatalf("Publish: %v", err)
	}
}

func TestPublishReachesOnlyTheConversationSubscribers(t *testing.T) {
	pubSub := NewPubSub()
	firstEvents, _ := subscribe(t, pubSub, 1)
	secondEvents, _ := subscribe(t, pubSub, 1)
	otherConversationEvents, _ := subscribe(t, pubSub, 2)

	publish(t, pubSub, 1, messageSent(10))

	for _, events := range []<-chan pubsub.Event{firstEvents, secondEvents} {
		if event := <-events; event.Message.ID != 10 {
			t.Errorf("event = %+v, want message 10", event)
		}
	}
	if len(otherConversationEvents) != 0 {
		t.Errorf("the other conversation got %d events, want none", len(otherConversationEvents))
	}
}

func TestUnsubscribeClosesTheEvents(t *testing.T) {
	pubSub := NewPubSub()
	events, unsubscribe := subscribe(t, pubSub, 1)

	unsubscribe()
	unsubscribe()
	publish(t, pubSub, 1, messageSent(10))

	if event, open := <-events; open {
		t.Fatalf("got %+v after unsubscribing, want the events closed", event)
	}
	if len(pubSub.subscribers) != 0 {
		t.Fatalf("subscribers = %v, want none", pubSub.subscribers)
	}
}

func TestSubscriberWithFullQueueIsDropped(t *testing.T) {
	pubSub := NewPubSub()
	slowEvents, _ := subscribe(t, pubSub, 1)
	fastEvents, _ := subscribe(t, pubSub, 1)

	for messageID := range int64(eventQueueSize + 1) {
		publish(t, pubSub, 1, messageSent(messageID))
		if event := <-fastEvents; event.Message.ID != messageID {
			t.Fatalf("fast subscriber got %+v, want message %d", event, messageID)
		}
	}

	receivedCount := 0
	for range slowEvents {
		receivedCount++
	}
	if receivedCount != eventQueueSize {
		t.Errorf("slow subscriber got %d events before being dropped, want %d",
			receivedCount, eventQueueSize)
	}
	publish(t, pubSub, 1, messageSent(100))
	if event := <-fastEvents; event.Message.ID != 100 {
		t.Errorf("fast subscriber got %+v after the drop, want message 100", event)
	}
}

func TestConcurrentSubscribePublishAndUnsubscribe(t *testing.T) {
	pubSub := NewPubSub()
	var waitGroup sync.WaitGroup
	for subscriberIndex := range 20 {
		events, unsubscribe := subscribe(t, pubSub, int64(subscriberIndex%3))
		waitGroup.Go(func() {
			for range 5 {
				if _, open := <-events; !open {
					break
				}
			}
			unsubscribe()
		})
	}
	for publisherIndex := range 6 {
		conversationID := int64(publisherIndex % 3)
		waitGroup.Go(func() {
			for messageID := range int64(200) {
				err := pubSub.Publish(t.Context(), conversationID, messageSent(messageID))
				if err != nil {
					t.Errorf("Publish: %v", err)
					return
				}
				_, unsubscribe, err := pubSub.Subscribe(t.Context(), conversationID)
				if err != nil {
					t.Errorf("Subscribe: %v", err)
					return
				}
				unsubscribe()
			}
		})
	}
	waitGroup.Wait()
}
