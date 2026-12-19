package children

import (
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/server/handlers/classes"
	"school-money-posix/backend/internal/storage"
)

type ChildRequest struct {
	FirstName string `json:"firstName" binding:"required"`
	LastName  string `json:"lastName" binding:"required"`
	BirthDate string `json:"birthDate" binding:"required" example:"2017-03-09"`
}

func (r ChildRequest) toChild(now time.Time) (model.Child, error) {
	c := model.Child{FirstName: strings.TrimSpace(r.FirstName), LastName: strings.TrimSpace(r.LastName)}
	if c.FirstName == "" || c.LastName == "" {
		return c, errors.New("firstName and lastName must not be blank")
	}

	birthDate, err := time.Parse(time.DateOnly, r.BirthDate)
	if err != nil {
		return c, errors.New("birthDate must be a date in YYYY-MM-DD format")
	}
	if birthDate.After(now.Add(14 * time.Hour)) {
		return c, errors.New("birthDate must not be in the future")
	}
	c.BirthDate = birthDate
	return c, nil
}

type AddParentRequest struct {
	Email string `json:"email" binding:"required,email"`
}

type ParentResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

type ChildResponse struct {
	ID        int64                        `json:"id"`
	FirstName string                       `json:"firstName"`
	LastName  string                       `json:"lastName"`
	BirthDate string                       `json:"birthDate" example:"2017-03-09"`
	AvatarURL *string                      `json:"avatarUrl"`
	Class     *classes.JoinedClassResponse `json:"class"`
	Parents   []ParentResponse             `json:"parents,omitempty"`
}

func NewChildResponse(c *model.Child, store storage.Storage) ChildResponse {
	resp := ChildResponse{
		ID:        c.ID,
		FirstName: c.FirstName,
		LastName:  c.LastName,
		BirthDate: c.BirthDate.Format(time.DateOnly),
		AvatarURL: avatar.URL(store, c.AvatarID),
	}
	if c.Membership != nil {
		class := classes.NewJoinedClassResponse(c.Membership)
		resp.Class = &class
	}
	for _, p := range c.Parents {
		resp.Parents = append(resp.Parents, ParentResponse{
			ID:        p.ID,
			FirstName: p.FirstName,
			LastName:  p.LastName,
			AvatarURL: avatar.URL(store, p.AvatarID),
		})
	}
	return resp
}
