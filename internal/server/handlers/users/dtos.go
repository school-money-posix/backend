package users

import (
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
)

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
		AvatarURL: avatar.Uploads{Store: store}.URL(u.AvatarID),
		Role:      u.Role,
	}
}
