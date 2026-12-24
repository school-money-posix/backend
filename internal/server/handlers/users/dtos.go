package users

import (
	"errors"
	"strings"

	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"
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

type ExternalAccountRequest struct {
	IBAN string `json:"iban" binding:"required" example:"PL61 1090 1014 0000 0712 1981 2874"`
}

func (r ExternalAccountRequest) toIBAN() (string, error) {
	iban := util.NormalizeIBAN(r.IBAN)
	if !util.ValidIBAN(iban) {
		return "", errors.New("iban must be a valid Polish IBAN")
	}
	if util.IsLedgerIBAN(iban) {
		return "", errors.New("iban must not be a SchoolMoney account")
	}
	return iban, nil
}

type UserResponse struct {
	ID           int64      `json:"id"`
	FirstName    string     `json:"firstName"`
	LastName     string     `json:"lastName"`
	Email        string     `json:"email"`
	AvatarURL    *string    `json:"avatarUrl"`
	ExternalIBAN *string    `json:"externalIban"`
	Role         model.Role `json:"role"`
}

type AvatarUploadResponse = avatar.UploadResponse

func NewUserResponse(u *model.User, store storage.Storage) UserResponse {
	return UserResponse{
		ID:           u.ID,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		Email:        u.Email,
		AvatarURL:    avatar.URL(store, u.AvatarID),
		ExternalIBAN: u.ExternalIBAN,
		Role:         u.Role,
	}
}
