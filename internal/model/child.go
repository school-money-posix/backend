package model

import "time"

type Child struct {
	ID        int64     `gorm:"primaryKey"`
	FirstName string    `gorm:"not null"`
	LastName  string    `gorm:"not null"`
	BirthDate time.Time `gorm:"type:date;not null"`
	AvatarID  *string
	// ponytail: the tag cascades both join-table FKs, so deleting a User would orphan their Children.
	// Users are never deleted today; give the join table its own model with RESTRICT on users if that changes.
	Parents []User `gorm:"many2many:child_parents;constraint:OnDelete:CASCADE"`
}
