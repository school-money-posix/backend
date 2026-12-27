package fundraiser

import (
	"time"

	"school-money-posix/backend/internal/model"
)

type Block struct {
	ID            int64      `gorm:"primaryKey"`
	FundraiserID  int64      `gorm:"not null;uniqueIndex:uq_fundraiser_blocks_active,where:unblocked_at IS NULL"`
	Fundraiser    Fundraiser `gorm:"constraint:OnDelete:RESTRICT"`
	BlockedByID   int64      `gorm:"not null"`
	BlockedBy     model.User `gorm:"constraint:OnDelete:RESTRICT"`
	Reason        string     `gorm:"type:text;not null"`
	BlockedAt     time.Time  `gorm:"not null"`
	UnblockedByID *int64
	UnblockedBy   *model.User `gorm:"constraint:OnDelete:RESTRICT"`
	UnblockReason *string     `gorm:"type:text"`
	UnblockedAt   *time.Time
}

func (Block) TableName() string {
	return "fundraiser_blocks"
}
