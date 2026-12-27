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

type PersonResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

func newUserResponse(u *model.User, store storage.Storage) PersonResponse {
	return PersonResponse{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, AvatarURL: avatar.URL(store, u.AvatarID)}
}

func newChildResponse(c *model.Child, store storage.Storage) PersonResponse {
	return PersonResponse{ID: c.ID, FirstName: c.FirstName, LastName: c.LastName, AvatarURL: avatar.URL(store, c.AvatarID)}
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
	IsBlocked             bool              `json:"isBlocked"`
	IsTreasurer           bool              `json:"isTreasurer"`
	Treasurer             PersonResponse    `json:"treasurer"`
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
		IsBlocked:        c.IsBlocked,
		IsTreasurer:      c.TreasurerID == userID,
		Treasurer:        newUserResponse(&c.Treasurer, store),
		ChildrenCount:    c.ChildrenCount,
		MyChildren:       make([]MyChildResponse, 0, len(c.Memberships)),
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

type JoinRequestResponse struct {
	Child       PersonResponse `json:"child"`
	RequestedBy PersonResponse `json:"requestedBy"`
	RequestedAt time.Time      `json:"requestedAt"`
}

func NewJoinRequestResponse(m *model.ClassMembership, store storage.Storage) JoinRequestResponse {
	return JoinRequestResponse{
		Child:       newChildResponse(&m.Child, store),
		RequestedBy: newUserResponse(&m.RequestedBy, store),
		RequestedAt: m.RequestedAt,
	}
}

type ParentResponse struct {
	PersonResponse
	Email string `json:"email"`
}

type ClassChildResponse struct {
	PersonResponse
	BirthDate string           `json:"birthDate" example:"2017-03-09"`
	JoinedAt  *time.Time       `json:"joinedAt"`
	Parents   []ParentResponse `json:"parents"`
}

func NewClassChildResponse(m *model.ClassMembership, store storage.Storage) ClassChildResponse {
	resp := ClassChildResponse{
		PersonResponse: newChildResponse(&m.Child, store),
		BirthDate:      m.Child.BirthDate.Format(time.DateOnly),
		JoinedAt:       m.JoinedAt,
		Parents:        make([]ParentResponse, 0, len(m.Child.Parents)),
	}
	for i := range m.Child.Parents {
		p := &m.Child.Parents[i]
		resp.Parents = append(resp.Parents, ParentResponse{PersonResponse: newUserResponse(p, store), Email: p.Email})
	}
	return resp
}
