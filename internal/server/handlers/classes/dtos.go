package classes

import (
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"
)

type CreateClassRequest struct {
	Name             string `json:"name" binding:"required" example:"3B"`
	School           string `json:"school" binding:"required" example:"Szkoła Podstawowa nr 12 w Łodzi"`
	RequiresApproval *bool  `json:"requiresApproval" binding:"required"`
}

func (r CreateClassRequest) toClass() (model.Class, error) {
	c := model.Class{Name: strings.TrimSpace(r.Name), School: strings.TrimSpace(r.School), RequiresApproval: *r.RequiresApproval}
	if c.Name == "" || c.School == "" {
		return c, errors.New("name and school must not be blank")
	}
	return c, nil
}

type TreasurerResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

type MyChildResponse struct {
	ID        int64                  `json:"id"`
	FirstName string                 `json:"firstName"`
	LastName  string                 `json:"lastName"`
	AvatarURL *string                `json:"avatarUrl"`
	Status    model.MembershipStatus `json:"status" enums:"pending,active"`
}

type ClassResponse struct {
	ID                    int64             `json:"id"`
	Name                  string            `json:"name" example:"3B"`
	School                string            `json:"school" example:"Szkoła Podstawowa nr 12 w Łodzi"`
	RequiresApproval      bool              `json:"requiresApproval"`
	IsTreasurer           bool              `json:"isTreasurer"`
	Treasurer             TreasurerResponse `json:"treasurer"`
	ChildrenCount         int64             `json:"childrenCount"`
	MyChildren            []MyChildResponse `json:"myChildren"`
	AccessCode            *string           `json:"accessCode,omitempty" example:"K7P-3QX"`
	AccessCodeGeneratedAt *time.Time        `json:"accessCodeGeneratedAt,omitempty"`
}

func NewClassResponse(c *model.Class, userID int64, store storage.Storage) ClassResponse {
	resp := ClassResponse{
		ID:               c.ID,
		Name:             c.Name,
		School:           c.School,
		RequiresApproval: c.RequiresApproval,
		IsTreasurer:      c.TreasurerID == userID,
		Treasurer: TreasurerResponse{
			ID:        c.Treasurer.ID,
			FirstName: c.Treasurer.FirstName,
			LastName:  c.Treasurer.LastName,
			AvatarURL: avatar.URL(store, c.Treasurer.AvatarID),
		},
		ChildrenCount: c.ChildrenCount,
		MyChildren:    make([]MyChildResponse, 0, len(c.Memberships)),
	}
	for _, m := range c.Memberships {
		resp.MyChildren = append(resp.MyChildren, MyChildResponse{
			ID:        m.Child.ID,
			FirstName: m.Child.FirstName,
			LastName:  m.Child.LastName,
			AvatarURL: avatar.URL(store, m.Child.AvatarID),
			Status:    m.Status(),
		})
	}
	if resp.IsTreasurer {
		code, generatedAt := util.FormatAccessCode(c.AccessCode), c.AccessCodeGeneratedAt
		resp.AccessCode, resp.AccessCodeGeneratedAt = &code, &generatedAt
	}
	return resp
}

type JoinClassRequest struct {
	ChildID    int64  `json:"childId" binding:"required"`
	AccessCode string `json:"accessCode" binding:"required" example:"K7P-3QX"`
}

type JoinedClassResponse struct {
	ID     int64                  `json:"id"`
	Name   string                 `json:"name" example:"3B"`
	School string                 `json:"school" example:"Szkoła Podstawowa nr 12 w Łodzi"`
	Status model.MembershipStatus `json:"status" enums:"pending,active"`
}

func NewJoinedClassResponse(m *model.ClassMembership) JoinedClassResponse {
	return JoinedClassResponse{ID: m.Class.ID, Name: m.Class.Name, School: m.Class.School, Status: m.Status()}
}
