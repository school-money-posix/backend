package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func EnsureAdmin(ctx context.Context, users user.UserRepository, cfg config.AdminConfig) error {
	existing, err := users.GetByEmail(ctx, cfg.Email)
	if err == nil {
		if existing.Role == model.RoleAdmin {
			return nil
		}
		if err := users.SetRole(ctx, existing.ID, model.RoleAdmin); err != nil {
			return fmt.Errorf("promote admin: %w", err)
		}
		slog.Info("promoted existing user to admin", "user_id", existing.ID)
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("get admin by email: %w", err)
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(cfg.Password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash admin password: %w", err)
	}

	admin, err := users.Create(ctx, user.CreateUserParams{
		FirstName:    cfg.FirstName,
		LastName:     cfg.LastName,
		Email:        cfg.Email,
		PasswordHash: string(passwordHash),
		Role:         model.RoleAdmin,
	})
	if err != nil {
		return fmt.Errorf("create admin: %w", err)
	}
	slog.Info("created admin user", "user_id", admin.ID)
	return nil
}

func EnsureExternalAccount(ctx context.Context, accounts ledger.Ledger) error {
	external, err := accounts.EnsureExternalAccount(ctx)
	if err != nil {
		return err
	}
	slog.Info("external account ready", "account_id", external.ID, "iban", external.IBAN)
	return nil
}
