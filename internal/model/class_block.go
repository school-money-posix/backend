package model

import "time"

type ClassBlock struct {
	ID            int64     `gorm:"primaryKey"`
	ClassID       int64     `gorm:"not null;uniqueIndex:uq_class_blocks_active,where:unblocked_at IS NULL"`
	Class         Class     `gorm:"constraint:OnDelete:RESTRICT"`
	BlockedByID   int64     `gorm:"not null"`
	BlockedBy     User      `gorm:"constraint:OnDelete:RESTRICT"`
	Reason        string    `gorm:"type:text;not null"`
	BlockedAt     time.Time `gorm:"not null"`
	UnblockedByID *int64
	UnblockedBy   *User   `gorm:"constraint:OnDelete:RESTRICT"`
	UnblockReason *string `gorm:"type:text"`
	UnblockedAt   *time.Time
}
