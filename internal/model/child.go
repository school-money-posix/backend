package model

import "time"

type Child struct {
	ID         int64     `gorm:"primaryKey"`
	FirstName  string    `gorm:"not null"`
	LastName   string    `gorm:"not null"`
	BirthDate  time.Time `gorm:"type:date;not null"`
	AvatarID   *string
	Parents    []User `gorm:"many2many:child_parents;constraint:OnDelete:CASCADE"`
	Membership *ClassMembership
}
