package model

import "time"

type Class struct {
	ID                     int64     `gorm:"primaryKey"`
	Name                   string    `gorm:"not null"`
	School                 string    `gorm:"not null"`
	RequiresApproval       bool      `gorm:"not null"`
	TreasurerID            int64     `gorm:"not null;index"`
	Treasurer              User      `gorm:"constraint:OnDelete:RESTRICT"`
	AccessCode             string    `gorm:"type:varchar(6);not null;uniqueIndex"`
	AccessCodeGeneratedAt  time.Time `gorm:"not null"`
	CreatedAt              time.Time `gorm:"not null"`
	Memberships            []ClassMembership
	ChildrenCount          int64 `gorm:"->;-:migration"`
	ActiveFundraisersCount int64 `gorm:"->;-:migration"`
	IsBlocked              bool  `gorm:"->;-:migration"`
}
