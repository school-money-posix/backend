package model

import "time"

type MembershipStatus string

const (
	MembershipStatusPending MembershipStatus = "pending"
	MembershipStatusActive  MembershipStatus = "active"
)

type ClassMembership struct {
	ChildID       int64 `gorm:"primaryKey;autoIncrement:false"`
	Child         Child
	ClassID       int64 `gorm:"not null;index"`
	Class         Class
	RequestedByID int64 `gorm:"not null"`
	RequestedBy   User
	RequestedAt   time.Time `gorm:"not null"`
	JoinedAt      *time.Time
}

func (m *ClassMembership) Status() MembershipStatus {
	if m.JoinedAt == nil {
		return MembershipStatusPending
	}
	return MembershipStatusActive
}
