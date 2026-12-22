package model

import "time"

// UserBlock is one blocking of a user's account. A block is active until it is lifted,
// and a user has at most one active block.
type UserBlock struct {
	ID            int64     `gorm:"primaryKey"`
	UserID        int64     `gorm:"not null;uniqueIndex:uq_user_blocks_active,where:unblocked_at IS NULL"`
	User          User      `gorm:"constraint:OnDelete:CASCADE"`
	BlockedByID   int64     `gorm:"not null"`
	BlockedBy     User      `gorm:"constraint:OnDelete:RESTRICT"`
	Reason        string    `gorm:"type:text;not null"`
	BlockedAt     time.Time `gorm:"not null"`
	UnblockedByID *int64
	UnblockedBy   *User   `gorm:"constraint:OnDelete:RESTRICT"`
	UnblockReason *string `gorm:"type:text"`
	UnblockedAt   *time.Time
}
