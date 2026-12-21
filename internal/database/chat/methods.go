package chat

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *chatRepository) ClassConversation(ctx context.Context, classID int64) (*model.Conversation, error) {
	return r.getOrCreate(ctx,
		model.Conversation{Kind: model.ConversationKindClass, ClassID: &classID},
		"class_id = ?", classID,
	)
}

func (r *chatRepository) DirectConversation(ctx context.Context, userID, otherID int64) (*model.Conversation, error) {
	low, high := min(userID, otherID), max(userID, otherID)
	return r.getOrCreate(ctx,
		model.Conversation{Kind: model.ConversationKindDirect, UserLowID: &low, UserHighID: &high},
		"user_low_id = ? AND user_high_id = ?", low, high,
	)
}

func (r *chatRepository) getOrCreate(ctx context.Context, c model.Conversation, query string, args ...any) (*model.Conversation, error) {
	found, err := gorm.G[model.Conversation](r.db).Where(query, args...).First(ctx)
	if err == nil {
		return &found, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// Two requests can get here together: the loser of the insert does nothing and reads the winner's row.
	c.CreatedAt = time.Now()
	if err := gorm.G[model.Conversation](r.db, clause.OnConflict{DoNothing: true}).Create(ctx, &c); err != nil {
		return nil, err
	}
	found, err = gorm.G[model.Conversation](r.db).Where(query, args...).First(ctx)
	if err != nil {
		return nil, err
	}
	return &found, nil
}

func (r *chatRepository) GetConversation(ctx context.Context, id int64) (*model.Conversation, error) {
	c, err := gorm.G[model.Conversation](r.db).Where("id = ?", id).First(ctx)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *chatRepository) CreateMessage(ctx context.Context, conversationID, senderID int64, body string) (*model.Message, error) {
	m := model.Message{ConversationID: conversationID, SenderID: senderID, Body: body, CreatedAt: time.Now()}
	if err := gorm.G[model.Message](r.db).Create(ctx, &m); err != nil {
		return nil, err
	}
	sender, err := gorm.G[model.User](r.db).Where("id = ?", senderID).First(ctx)
	if err != nil {
		return nil, err
	}
	m.Sender = sender
	return &m, nil
}

func (r *chatRepository) ListMessages(ctx context.Context, conversationID int64, page MessagePage) ([]model.Message, error) {
	query := gorm.G[model.Message](r.db).Preload("Sender", nil).Where("conversation_id = ?", conversationID)
	if page.After > 0 {
		return query.Where("id > ?", page.After).Order("id").Limit(page.Limit).Find(ctx)
	}
	if page.Before > 0 {
		query = query.Where("id < ?", page.Before)
	}
	messages, err := query.Order("id DESC").Limit(page.Limit).Find(ctx)
	if err != nil {
		return nil, err
	}
	slices.Reverse(messages)
	return messages, nil
}

func (r *chatRepository) MarkRead(ctx context.Context, conversationID, userID int64) error {
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO conversation_reads (conversation_id, user_id, last_read_message_id)
		SELECT @conversation, @user, COALESCE(MAX(id), 0) FROM messages WHERE conversation_id = @conversation
		ON CONFLICT (conversation_id, user_id) DO UPDATE
		SET last_read_message_id = GREATEST(conversation_reads.last_read_message_id, EXCLUDED.last_read_message_id)`,
		sql.Named("conversation", conversationID), sql.Named("user", userID),
	).Error
}

func (r *chatRepository) Unread(ctx context.Context, conversationID, userID int64) (int64, error) {
	var unread int64
	err := r.db.WithContext(ctx).Raw(`
		SELECT count(*) FROM messages
		WHERE conversation_id = @conversation AND sender_id <> @user
		AND id > COALESCE((SELECT last_read_message_id FROM conversation_reads WHERE conversation_id = @conversation AND user_id = @user), 0)`,
		sql.Named("conversation", conversationID), sql.Named("user", userID),
	).Scan(&unread).Error
	return unread, err
}

// ClassChat returns the class chat for the treasurer or for a parent of a child that has joined the class.
// Anyone else gets gorm.ErrRecordNotFound, the same as for a class that does not exist.
func (r *chatRepository) ClassChat(ctx context.Context, classID, userID int64) (*ClassChat, error) {
	c, err := gorm.G[model.Class](r.db).Preload("Treasurer", nil).
		Where("id = @class AND (treasurer_id = @user OR EXISTS ("+activeParent+" AND cm.class_id = @class AND cp.user_id = @user))",
			sql.Named("class", classID), sql.Named("user", userID)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	var parents int64
	err = r.db.WithContext(ctx).Raw(`SELECT count(DISTINCT cp.user_id) FROM class_memberships cm
		JOIN child_parents cp ON cp.child_id = cm.child_id
		WHERE cm.class_id = ? AND cm.joined_at IS NOT NULL`, classID).Scan(&parents).Error
	if err != nil {
		return nil, err
	}
	return &ClassChat{Class: c, ParentCount: parents}, nil
}

// activeParent starts a query over parents of children that have joined a class (not just asked to).
const activeParent = `SELECT 1 FROM class_memberships cm JOIN child_parents cp ON cp.child_id = cm.child_id WHERE cm.joined_at IS NOT NULL`
