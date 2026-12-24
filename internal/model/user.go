package model

import "time"

type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

type User struct {
	ID           int64  `gorm:"primaryKey"`
	FirstName    string `gorm:"not null"`
	LastName     string `gorm:"not null"`
	Email        string `gorm:"not null;uniqueIndex"`
	PasswordHash string `gorm:"not null"`
	AvatarID     *string
	ExternalIBAN *string   `gorm:"type:varchar(28)"`
	Role         Role      `gorm:"type:varchar(16);not null;default:'user'"`
	CreatedAt    time.Time `gorm:"not null;default:now()"`

	WalletAccountID *int64   `gorm:"uniqueIndex"`
	WalletAccount   *Account `gorm:"foreignKey:WalletAccountID;constraint:OnDelete:RESTRICT"`
}
