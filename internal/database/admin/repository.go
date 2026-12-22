package admin

import (
	"context"
	"errors"

	"school-money-posix/backend/internal/model"

	"gorm.io/gorm"
)

var (
	ErrAlreadyBlocked = errors.New("user is already blocked")
	ErrNotBlocked     = errors.New("user is not blocked")
	ErrUserIsAdmin    = errors.New("admins can't be blocked")
)

type Status string

const (
	StatusAny     Status = ""
	StatusActive  Status = "active"
	StatusBlocked Status = "blocked"
)

type AdminRepository interface {
	ListUsers(ctx context.Context, params ListUsersParams) (*UserList, error)
	IsBlocked(ctx context.Context, userID int64) (bool, error)
	BlockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error)
	UnblockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error)
}

type adminRepository struct {
	db *gorm.DB
}

func NewAdminRepository(db *gorm.DB) AdminRepository {
	return &adminRepository{db: db}
}

type ListUsersParams struct {
	Search string
	Status Status
	Limit  int
	Offset int
}

type UserList struct {
	Items []UserListItem
	Total int64
}

type UserListItem struct {
	User        model.User
	IsTreasurer bool
	Classes     []string
	// Block is the active block of the user, nil if the account is not blocked.
	Block *model.UserBlock
}
