package database

import (
	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.User{},
		&model.UserBlock{},
		&model.Child{},
		&model.Account{},
		&model.Transfer{},
		&model.Class{},
		&model.ClassMembership{},
		&model.Conversation{},
		&model.Message{},
		&model.ConversationRead{},
		&model.Fundraiser{},
		&model.FundraiserPayment{},
	)
}
