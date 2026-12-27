package admin

import (
	"context"
	"errors"

	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

var (
	ErrAlreadyBlocked = errors.New("already blocked")
	ErrNotBlocked     = errors.New("not blocked")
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
	GetUser(ctx context.Context, id int64) (*UserDetails, error)
	IsBlocked(ctx context.Context, userID int64) (bool, error)
	BlockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error)
	UnblockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error)
	ListClasses(ctx context.Context, params ListClassesParams) (*ClassList, error)
	BlockClass(ctx context.Context, classID, adminID int64, reason string) error
	UnblockClass(ctx context.Context, classID, adminID int64, reason string) error
	ListFundraisers(ctx context.Context, params ListFundraisersParams) (*FundraiserList, error)
	BlockFundraiser(ctx context.Context, fundraiserID, adminID int64, reason string) error
	UnblockFundraiser(ctx context.Context, fundraiserID, adminID int64, reason string) error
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

// UserDetails is a user with everything an admin needs to decide about blocking them.
type UserDetails struct {
	User        model.User
	IsTreasurer bool
	Classes     []UserClass
	Children    []model.Child
	// Blocks is the whole history of the user's blocks, newest first, with the admins loaded.
	Blocks []model.UserBlock
}

// UserClass is a class the user treasures or has an approved child in.
type UserClass struct {
	ID          int64
	Name        string
	School      string
	IsTreasurer bool
}

type ListClassesParams struct {
	Search string
	Status Status
	Limit  int
	Offset int
}

type ClassList struct {
	Items []ClassListItem
	Total int64
}

type ClassListItem struct {
	Class model.Class
	Block *model.ClassBlock
}

type ListFundraisersParams struct {
	Search string
	Status fundraisermodel.Status
	Limit  int
	Offset int
}

type FundraiserList struct {
	Items []FundraiserListItem
	Total int64
}

type FundraiserListItem struct {
	Fundraiser fundraisermodel.Fundraiser
	Block      *fundraisermodel.Block
}
