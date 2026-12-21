package model

import "time"

type ConversationKind string

const (
	ConversationKindClass  ConversationKind = "class"
	ConversationKindDirect ConversationKind = "direct"
)

// A class conversation is the group chat of one class. A direct conversation is private between two users;
// the user with the lower ID is stored in UserLowID so a pair of users has exactly one conversation.
type Conversation struct {
	ID         int64            `gorm:"primaryKey"`
	Kind       ConversationKind `gorm:"type:varchar(16);not null;check:chk_conversations_kind_matches_columns,(kind = 'class' AND class_id IS NOT NULL AND user_low_id IS NULL AND user_high_id IS NULL) OR (kind = 'direct' AND class_id IS NULL AND user_low_id IS NOT NULL AND user_high_id IS NOT NULL AND user_low_id < user_high_id)"`
	ClassID    *int64           `gorm:"uniqueIndex"`
	Class      *Class           `gorm:"constraint:OnDelete:RESTRICT"`
	UserLowID  *int64           `gorm:"uniqueIndex:idx_conversations_pair"`
	UserLow    *User            `gorm:"foreignKey:UserLowID;constraint:OnDelete:RESTRICT"`
	UserHighID *int64           `gorm:"uniqueIndex:idx_conversations_pair;index"`
	UserHigh   *User            `gorm:"foreignKey:UserHighID;constraint:OnDelete:RESTRICT"`
	CreatedAt  time.Time        `gorm:"not null"`
}

type Message struct {
	ID             int64        `gorm:"primaryKey;index:idx_messages_conversation_id_id,priority:2"`
	ConversationID int64        `gorm:"not null;index:idx_messages_conversation_id_id,priority:1"`
	Conversation   Conversation `gorm:"constraint:OnDelete:CASCADE"`
	SenderID       int64        `gorm:"not null"`
	Sender         User         `gorm:"constraint:OnDelete:RESTRICT"`
	Body           string       `gorm:"type:text;not null;check:chk_messages_body_not_blank,body !~ '^[[:space:]]*$'"`
	CreatedAt      time.Time    `gorm:"not null"`
}

// ConversationRead remembers the last message a user has seen in a conversation.
type ConversationRead struct {
	ConversationID    int64 `gorm:"primaryKey;autoIncrement:false;constraint:OnDelete:CASCADE"`
	UserID            int64 `gorm:"primaryKey;autoIncrement:false;constraint:OnDelete:CASCADE"`
	LastReadMessageID int64 `gorm:"not null"`
}
