package users

import (
	"errors"
	"strings"

	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

type UpdateProfileRequest struct {
	FirstName string `json:"firstName" binding:"required"`
	LastName  string `json:"lastName" binding:"required"`
	Email     string `json:"email" binding:"required,email"`
}

func (r UpdateProfileRequest) toParams() (user.UpdateProfileParams, error) {
	p := user.UpdateProfileParams{FirstName: strings.TrimSpace(r.FirstName), LastName: strings.TrimSpace(r.LastName), Email: r.Email}
	if p.FirstName == "" || p.LastName == "" {
		return p, errors.New("firstName and lastName must not be blank")
	}
	return p, nil
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword" binding:"required"`
	NewPassword     string `json:"newPassword" binding:"required,min=8,max=72"`
}

type UserResponse struct {
	ID        int64      `json:"id"`
	FirstName string     `json:"firstName"`
	LastName  string     `json:"lastName"`
	Email     string     `json:"email"`
	AvatarURL *string    `json:"avatarUrl"`
	Role      model.Role `json:"role"`
}

type AvatarUploadResponse = avatar.UploadResponse

func NewUserResponse(u *model.User, store storage.Storage) UserResponse {
	return UserResponse{
		ID:        u.ID,
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Email:     u.Email,
		AvatarURL: avatar.URL(store, u.AvatarID),
		Role:      u.Role,
	}
}
