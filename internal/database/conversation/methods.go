package conversation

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

const messagePageSize = 50

func (repository *conversationRepository) GetOrCreateClassConversation(
	ctx context.Context, classID int64,
) (*model.Conversation, error) {
	return repository.getOrCreateConversation(ctx,
		model.Conversation{Kind: model.ConversationKindClass, ClassID: &classID},
		"class_id = ?", classID,
	)
}

func (repository *conversationRepository) GetOrCreateDirectConversation(
	ctx context.Context, userID, otherUserID int64,
) (*model.Conversation, error) {
	lowerUserID, higherUserID := min(userID, otherUserID), max(userID, otherUserID)
	return repository.getOrCreateConversation(ctx,
		model.Conversation{
			Kind:       model.ConversationKindDirect,
			UserLowID:  &lowerUserID,
			UserHighID: &higherUserID,
		},
		"user_low_id = ? AND user_high_id = ?", lowerUserID, higherUserID,
	)
}

func (repository *conversationRepository) getOrCreateConversation(
	ctx context.Context, newConversation model.Conversation, condition string, args ...any,
) (*model.Conversation, error) {
	existing, err := gorm.G[model.Conversation](repository.db).
		Where(condition, args...).
		First(ctx)
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	newConversation.CreatedAt = time.Now()
	ignoreConflict := clause.OnConflict{DoNothing: true}
	err = gorm.G[model.Conversation](repository.db, ignoreConflict).Create(ctx, &newConversation)
	if err != nil {
		return nil, err
	}
	stored, err := gorm.G[model.Conversation](repository.db).
		Where(condition, args...).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &stored, nil
}

func (repository *conversationRepository) GetConversation(
	ctx context.Context, id int64,
) (*model.Conversation, error) {
	conversation, err := gorm.G[model.Conversation](repository.db).
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return nil, err
	}
	return &conversation, nil
}

func (repository *conversationRepository) CreateMessage(
	ctx context.Context, conversationID, senderID int64, body string,
) (*model.Message, error) {
	message := model.Message{
		ConversationID: conversationID,
		SenderID:       senderID,
		Body:           body,
		CreatedAt:      time.Now(),
	}
	if err := gorm.G[model.Message](repository.db).Create(ctx, &message); err != nil {
		return nil, err
	}
	sender, err := gorm.G[model.User](repository.db).
		Where("id = ?", senderID).
		First(ctx)
	if err != nil {
		return nil, err
	}
	message.Sender = sender
	return &message, nil
}

func (repository *conversationRepository) ListMessages(
	ctx context.Context, conversationID int64, cursor MessageCursor,
) ([]model.Message, error) {
	query := gorm.G[model.Message](repository.db).
		Preload("Sender", nil).
		Where("conversation_id = ?", conversationID)
	if cursor.AfterID > 0 {
		return query.
			Where("id > ?", cursor.AfterID).
			Order("id").
			Limit(messagePageSize).
			Find(ctx)
	}
	if cursor.BeforeID > 0 {
		query = query.Where("id < ?", cursor.BeforeID)
	}
	messages, err := query.
		Order("id DESC").
		Limit(messagePageSize).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	slices.Reverse(messages)
	return messages, nil
}

func (repository *conversationRepository) MarkConversationRead(
	ctx context.Context, conversationID, userID int64,
) error {
	return repository.db.
		WithContext(ctx).
		Exec(`
			INSERT INTO conversation_reads (conversation_id, user_id, last_read_message_id)
			SELECT @conversation, @user, COALESCE(MAX(id), 0)
			FROM messages WHERE conversation_id = @conversation
			ON CONFLICT (conversation_id, user_id) DO UPDATE
			SET last_read_message_id = GREATEST(
				conversation_reads.last_read_message_id,
				EXCLUDED.last_read_message_id
			)`,
			sql.Named("conversation", conversationID),
			sql.Named("user", userID),
		).
		Error
}

func (repository *conversationRepository) CountUnreadMessages(
	ctx context.Context, conversationID, userID int64,
) (int64, error) {
	var unreadCount int64
	err := repository.db.
		WithContext(ctx).
		Raw(`
			SELECT count(*) FROM messages
			WHERE conversation_id = @conversation AND sender_id <> @user
			AND id > COALESCE((
				SELECT last_read_message_id FROM conversation_reads
				WHERE conversation_id = @conversation AND user_id = @user
			), 0)`,
			sql.Named("conversation", conversationID),
			sql.Named("user", userID),
		).
		Scan(&unreadCount).
		Error
	return unreadCount, err
}

func (repository *conversationRepository) GetClassConversationDetails(
	ctx context.Context, classID, userID int64,
) (*ClassConversationDetails, error) {
	class, err := gorm.G[model.Class](repository.db).
		Preload("Treasurer", nil).
		Where(`
			id = @class AND (treasurer_id = @user OR EXISTS (
				SELECT 1 FROM class_memberships
				JOIN child_parents ON child_parents.child_id = class_memberships.child_id
				WHERE class_memberships.joined_at IS NOT NULL
				AND class_memberships.class_id = @class
				AND child_parents.user_id = @user
			))`,
			sql.Named("class", classID),
			sql.Named("user", userID),
		).
		First(ctx)
	if err != nil {
		return nil, err
	}
	var parentCount int64
	err = repository.db.
		WithContext(ctx).
		Raw(`
			SELECT count(DISTINCT child_parents.user_id) FROM class_memberships
			JOIN child_parents ON child_parents.child_id = class_memberships.child_id
			WHERE class_memberships.class_id = ? AND class_memberships.joined_at IS NOT NULL`,
			classID,
		).
		Scan(&parentCount).
		Error
	if err != nil {
		return nil, err
	}
	return &ClassConversationDetails{Class: class, ParentCount: parentCount}, nil
}
