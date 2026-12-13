package children

import (
	"errors"
	"strings"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

const dateLayout = "2006-01-02"

type ChildRequest struct {
	FirstName string `json:"firstName" binding:"required"`
	LastName  string `json:"lastName" binding:"required"`
	BirthDate string `json:"birthDate" binding:"required" example:"2017-03-09"`
}

// toChild trims the names and checks what binding tags cannot: non-blank names and a real,
// past birth date.
func (r ChildRequest) toChild(now time.Time) (model.Child, error) {
	c := model.Child{FirstName: strings.TrimSpace(r.FirstName), LastName: strings.TrimSpace(r.LastName)}
	if c.FirstName == "" || c.LastName == "" {
		return c, errors.New("firstName and lastName must not be blank")
	}

	birthDate, err := time.Parse(dateLayout, r.BirthDate)
	if err != nil {
		return c, errors.New("birthDate must be a date in YYYY-MM-DD format")
	}
	if birthDate.After(now) {
		return c, errors.New("birthDate must not be in the future")
	}
	c.BirthDate = birthDate
	return c, nil
}

type ParentResponse struct {
	ID        int64   `json:"id"`
	FirstName string  `json:"firstName"`
	LastName  string  `json:"lastName"`
	AvatarURL *string `json:"avatarUrl"`
}

type ChildResponse struct {
	ID        int64            `json:"id"`
	FirstName string           `json:"firstName"`
	LastName  string           `json:"lastName"`
	BirthDate string           `json:"birthDate" example:"2017-03-09"`
	AvatarURL *string          `json:"avatarUrl"`
	Parents   []ParentResponse `json:"parents,omitempty"`
}

func NewChildResponse(c *model.Child, store storage.Storage) ChildResponse {
	resp := ChildResponse{
		ID:        c.ID,
		FirstName: c.FirstName,
		LastName:  c.LastName,
		BirthDate: c.BirthDate.Format(dateLayout),
		AvatarURL: avatar.URL(store, c.AvatarID),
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
