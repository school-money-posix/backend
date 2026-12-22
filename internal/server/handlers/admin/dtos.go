package admin

import (
	"errors"
	"strings"
	"time"

	adminrepo "school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

type UsersQuery struct {
	Search string `form:"search" binding:"max=100"`
	Status string `form:"status" binding:"omitempty,oneof=active blocked"`
	Limit  int    `form:"limit,default=20" binding:"min=1,max=100"`
	Offset int    `form:"offset" binding:"min=0"`
}

type ReasonRequest struct {
	Reason string `json:"reason" binding:"required,max=1000" example:"Complaints from parents about unexplained payouts"`
}

func (r ReasonRequest) toReason() (string, error) {
	reason := strings.TrimSpace(r.Reason)
	if reason == "" {
		return "", errors.New("reason must not be blank")
	}
	return reason, nil
}

type UserRole string

const (
	RoleTreasurer UserRole = "treasurer"
	RoleParent    UserRole = "parent"
)

type UserStatus string

const (
	StatusActive  UserStatus = "active"
	StatusBlocked UserStatus = "blocked"
)

type BlockResponse struct {
	BlockedAt time.Time `json:"blockedAt"`
	Reason    string    `json:"reason"`
}

type UserResponse struct {
	ID           int64          `json:"id"`
	FirstName    string         `json:"firstName"`
	LastName     string         `json:"lastName"`
	Email        string         `json:"email"`
	AvatarURL    *string        `json:"avatarUrl"`
	Role         UserRole       `json:"role" enums:"treasurer,parent"`
	Classes      []string       `json:"classes" example:"3B,1A"`
	RegisteredAt time.Time      `json:"registeredAt"`
	Status       UserStatus     `json:"status" enums:"active,blocked"`
	Block        *BlockResponse `json:"block" extensions:"x-nullable"`
}

func newUserResponse(it adminrepo.UserListItem, store storage.Storage) UserResponse {
	role := RoleParent
	if it.IsTreasurer {
		role = RoleTreasurer
	}
	resp := UserResponse{
		ID:           it.User.ID,
		FirstName:    it.User.FirstName,
		LastName:     it.User.LastName,
		Email:        it.User.Email,
		AvatarURL:    avatar.URL(store, it.User.AvatarID),
		Role:         role,
		Classes:      it.Classes,
		RegisteredAt: it.User.CreatedAt,
		Status:       StatusActive,
	}
	if it.Block != nil {
		resp.Status = StatusBlocked
		resp.Block = &BlockResponse{BlockedAt: it.Block.BlockedAt, Reason: it.Block.Reason}
	}
	return resp
}

type UsersResponse struct {
	Items []UserResponse `json:"items"`
	Total int64          `json:"total"`
}

func newUsersResponse(list *adminrepo.UserList, store storage.Storage) UsersResponse {
	items := make([]UserResponse, 0, len(list.Items))
	for _, it := range list.Items {
		items = append(items, newUserResponse(it, store))
	}
	return UsersResponse{Items: items, Total: list.Total}
}
