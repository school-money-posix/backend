package database

import (
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

func Migrate(db *gorm.DB) error {
	if err := renamePayoutIBAN(db); err != nil {
		return err
	}
	return db.AutoMigrate(
		&model.User{},
		&model.UserBlock{},
		&model.Child{},
		&model.Account{},
		&model.Transfer{},
		&model.Class{},
		&model.ClassBlock{},
		&model.ClassMembership{},
		&model.Conversation{},
		&model.Message{},
		&model.ConversationRead{},
		&fundraiser.Fundraiser{},
		&fundraiser.Block{},
		&fundraiser.Payment{},
		&fundraiser.Payout{},
		&fundraiser.Invoice{},
	)
}

func renamePayoutIBAN(db *gorm.DB) error {
	migrator := db.Migrator()
	if !migrator.HasColumn(&model.User{}, "payout_iban") || migrator.HasColumn(&model.User{}, "external_iban") {
		return nil
	}
	return migrator.RenameColumn(&model.User{}, "payout_iban", "external_iban")
}
