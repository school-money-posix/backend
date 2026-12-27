package admin

import (
	"errors"
	"strings"
	"time"

	adminrepo "school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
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

type ClassResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name" example:"3B"`
	School      string `json:"school" example:"SP 12 Lodz"`
	IsTreasurer bool   `json:"isTreasurer"`
}

type ChildClassResponse struct {
	ID     int64                  `json:"id"`
	Name   string                 `json:"name" example:"3B"`
	Status model.MembershipStatus `json:"status" enums:"pending,active"`
}

type ChildResponse struct {
	ID        int64               `json:"id"`
	FirstName string              `json:"firstName"`
	LastName  string              `json:"lastName"`
	AvatarURL *string             `json:"avatarUrl"`
	Class     *ChildClassResponse `json:"class" extensions:"x-nullable"`
}

type AdminResponse struct {
	ID        int64  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

type BlockRecordResponse struct {
	ID            int64          `json:"id"`
	Reason        string         `json:"reason"`
	BlockedAt     time.Time      `json:"blockedAt"`
	BlockedBy     AdminResponse  `json:"blockedBy"`
	UnblockReason *string        `json:"unblockReason" extensions:"x-nullable"`
	UnblockedAt   *time.Time     `json:"unblockedAt" extensions:"x-nullable"`
	UnblockedBy   *AdminResponse `json:"unblockedBy" extensions:"x-nullable"`
}

type UserDetailsResponse struct {
	ID           int64                 `json:"id"`
	FirstName    string                `json:"firstName"`
	LastName     string                `json:"lastName"`
	Email        string                `json:"email"`
	AvatarURL    *string               `json:"avatarUrl"`
	Role         UserRole              `json:"role" enums:"treasurer,parent"`
	RegisteredAt time.Time             `json:"registeredAt"`
	Status       UserStatus            `json:"status" enums:"active,blocked"`
	Block        *BlockResponse        `json:"block" extensions:"x-nullable"`
	Classes      []ClassResponse       `json:"classes"`
	Children     []ChildResponse       `json:"children"`
	Blocks       []BlockRecordResponse `json:"blocks"`
}

func newUserDetailsResponse(d *adminrepo.UserDetails, store storage.Storage) UserDetailsResponse {
	role := RoleParent
	if d.IsTreasurer {
		role = RoleTreasurer
	}
	resp := UserDetailsResponse{
		ID:           d.User.ID,
		FirstName:    d.User.FirstName,
		LastName:     d.User.LastName,
		Email:        d.User.Email,
		AvatarURL:    avatar.URL(store, d.User.AvatarID),
		Role:         role,
		RegisteredAt: d.User.CreatedAt,
		Status:       StatusActive,
		Classes:      make([]ClassResponse, 0, len(d.Classes)),
		Children:     make([]ChildResponse, 0, len(d.Children)),
		Blocks:       make([]BlockRecordResponse, 0, len(d.Blocks)),
	}
	for _, c := range d.Classes {
		resp.Classes = append(resp.Classes, ClassResponse{ID: c.ID, Name: c.Name, School: c.School, IsTreasurer: c.IsTreasurer})
	}
	for _, c := range d.Children {
		child := ChildResponse{ID: c.ID, FirstName: c.FirstName, LastName: c.LastName, AvatarURL: avatar.URL(store, c.AvatarID)}
		if c.Membership != nil {
			child.Class = &ChildClassResponse{ID: c.Membership.ClassID, Name: c.Membership.Class.Name, Status: c.Membership.Status()}
		}
		resp.Children = append(resp.Children, child)
	}
	for _, b := range d.Blocks {
		record := BlockRecordResponse{
			ID:            b.ID,
			Reason:        b.Reason,
			BlockedAt:     b.BlockedAt,
			BlockedBy:     AdminResponse{ID: b.BlockedByID, FirstName: b.BlockedBy.FirstName, LastName: b.BlockedBy.LastName},
			UnblockReason: b.UnblockReason,
			UnblockedAt:   b.UnblockedAt,
		}
		if b.UnblockedBy != nil {
			record.UnblockedBy = &AdminResponse{ID: b.UnblockedBy.ID, FirstName: b.UnblockedBy.FirstName, LastName: b.UnblockedBy.LastName}
		}
		if b.UnblockedAt == nil {
			resp.Status = StatusBlocked
			resp.Block = &BlockResponse{BlockedAt: b.BlockedAt, Reason: b.Reason}
		}
		resp.Blocks = append(resp.Blocks, record)
	}
	return resp
}

type ClassesQuery struct {
	Search string `form:"search" binding:"max=100"`
	Status string `form:"status" binding:"omitempty,oneof=active blocked"`
	Limit  int    `form:"limit,default=20" binding:"min=1,max=100"`
	Offset int    `form:"offset" binding:"min=0"`
}

type TreasurerResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	Email     string  `json:"email"`
	AvatarURL *string `json:"avatarUrl"`
}

func newTreasurerResponse(u *model.User, store storage.Storage) TreasurerResponse {
	return TreasurerResponse{
		ID:        u.ID,
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Email:     u.Email,
		AvatarURL: avatar.URL(store, u.AvatarID),
	}
}

type ClassListItemResponse struct {
	ID                     int64             `json:"id"`
	Name                   string            `json:"name" example:"3B"`
	School                 string            `json:"school" example:"SP 12 Lodz"`
	Treasurer              TreasurerResponse `json:"treasurer"`
	ChildrenCount          int64             `json:"childrenCount" example:"24"`
	ActiveFundraisersCount int64             `json:"activeFundraisersCount" example:"2"`
	Status                 adminrepo.Status  `json:"status" enums:"active,blocked"`
	Block                  *BlockResponse    `json:"block" extensions:"x-nullable"`
}

func newClassListItemResponse(it adminrepo.ClassListItem, store storage.Storage) ClassListItemResponse {
	resp := ClassListItemResponse{
		ID:                     it.Class.ID,
		Name:                   it.Class.Name,
		School:                 it.Class.School,
		Treasurer:              newTreasurerResponse(&it.Class.Treasurer, store),
		ChildrenCount:          it.Class.ChildrenCount,
		ActiveFundraisersCount: it.Class.ActiveFundraisersCount,
		Status:                 adminrepo.StatusActive,
	}
	if it.Block != nil {
		resp.Status = adminrepo.StatusBlocked
		resp.Block = &BlockResponse{BlockedAt: it.Block.BlockedAt, Reason: it.Block.Reason}
	}
	return resp
}

type ClassesResponse struct {
	Items []ClassListItemResponse `json:"items"`
	Total int64                   `json:"total"`
}

func newClassesResponse(list *adminrepo.ClassList, store storage.Storage) ClassesResponse {
	items := make([]ClassListItemResponse, 0, len(list.Items))
	for _, it := range list.Items {
		items = append(items, newClassListItemResponse(it, store))
	}
	return ClassesResponse{Items: items, Total: list.Total}
}

type FundraisersQuery struct {
	Search string `form:"search" binding:"max=100"`
	Status string `form:"status" binding:"omitempty,oneof=open closed blocked"`
	Limit  int    `form:"limit,default=20" binding:"min=1,max=100"`
	Offset int    `form:"offset" binding:"min=0"`
}

type FundraiserClassResponse struct {
	ID     int64  `json:"id"`
	Name   string `json:"name" example:"3B"`
	School string `json:"school" example:"SP 12 Lodz"`
}

type FundraiserListItemResponse struct {
	ID              int64                   `json:"id"`
	Goal            string                  `json:"goal" example:"Theatre trip"`
	Class           FundraiserClassResponse `json:"class"`
	Treasurer       TreasurerResponse       `json:"treasurer"`
	CollectedAmount int64                   `json:"collectedAmount" example:"88000"`
	TargetAmount    int64                   `json:"targetAmount" example:"96000"`
	EndDate         string                  `json:"endDate" example:"2026-12-15"`
	Status          fundraisermodel.Status  `json:"status" enums:"open,closed,blocked"`
	Block           *BlockResponse          `json:"block" extensions:"x-nullable"`
}

func newFundraiserListItemResponse(it adminrepo.FundraiserListItem, store storage.Storage) FundraiserListItemResponse {
	f := it.Fundraiser
	resp := FundraiserListItemResponse{
		ID:              f.ID,
		Goal:            f.Goal,
		Class:           FundraiserClassResponse{ID: f.Class.ID, Name: f.Class.Name, School: f.Class.School},
		Treasurer:       newTreasurerResponse(&f.Class.Treasurer, store),
		CollectedAmount: f.CollectedAmount,
		TargetAmount:    f.TargetAmount(),
		EndDate:         f.EndDate.Format(time.DateOnly),
		Status:          f.Status(),
	}
	if it.Block != nil {
		resp.Block = &BlockResponse{BlockedAt: it.Block.BlockedAt, Reason: it.Block.Reason}
	}
	return resp
}

type FundraisersResponse struct {
	Items []FundraiserListItemResponse `json:"items"`
	Total int64                        `json:"total"`
}

func newFundraisersResponse(list *adminrepo.FundraiserList, store storage.Storage) FundraisersResponse {
	items := make([]FundraiserListItemResponse, 0, len(list.Items))
	for _, it := range list.Items {
		items = append(items, newFundraiserListItemResponse(it, store))
	}
	return FundraisersResponse{Items: items, Total: list.Total}
}
