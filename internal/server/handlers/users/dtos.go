package users

import (
	"school-money-posix/backend/internal/model"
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

type AvatarUploadRequest struct {
	ContentType string `json:"contentType" binding:"required,oneof=image/jpeg image/png"`
	Size        int64  `json:"size" binding:"required,min=1,max=1048576"`
}

type AvatarUploadResponse struct {
	UploadURL string `json:"uploadUrl"`
}

func NewUserResponse(u *model.User, store storage.Storage) UserResponse {
	var avatarURL *string
	if u.AvatarID != nil {
		url := store.PublicURL(storage.AvatarsBucket, *u.AvatarID)
		avatarURL = &url
	}

	return UserResponse{
		ID:        u.ID,
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Email:     u.Email,
		AvatarURL: avatarURL,
		Role:      u.Role,
	}
}
