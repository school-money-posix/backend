package users

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	basePath           = "/user"
	avatarUploadURLTTL = avatar.UploadURLTTL
)

type userStore interface {
	GetByID(ctx context.Context, id int64) (*model.User, error)
	SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error)
	UpdateProfile(ctx context.Context, id int64, params user.UpdateProfileParams) (*model.User, error)
	SetPasswordHash(ctx context.Context, id int64, passwordHash string) error
	SetExternalIBAN(ctx context.Context, id int64, iban string) (*model.User, error)
}

type Handler struct {
	users   userStore
	avatars avatar.Uploads
}

func NewHandler(users userStore, store storage.Storage) *Handler {
	return &Handler{users: users, avatars: avatar.Uploads{Store: store, NotFound: userNotFoundMessage}}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("/me", h.Me)
	g.PUT("/me", h.UpdateProfile)
	g.PUT("/me/password", h.ChangePassword)
	g.PUT("/me/external-account", h.SetExternalAccount)
	g.POST("/me/avatar/upload-url", h.RequestAvatarUpload)
	g.POST("/me/avatar/uploaded", h.ConfirmAvatarUpload)
	g.DELETE("/me/avatar", h.DeleteAvatar)
}

// @Tags users
// @Success 204
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /user/me/avatar [delete]
func (h *Handler) DeleteAvatar(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	h.avatars.Delete(ctx, h.swapAvatar(userID))
}

func (h *Handler) Me(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	u, err := h.users.GetByID(ctx.Request.Context(), userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		userNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user", err)
		return
	}

	ctx.JSON(http.StatusOK, NewUserResponse(u, h.avatars.Store))
}

func (h *Handler) UpdateProfile(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req UpdateProfileRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	params, err := req.toParams()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	u, err := h.users.UpdateProfile(ctx.Request.Context(), userID, params)
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		handlers.Error(ctx, http.StatusConflict, "email already taken")
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		userNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "update profile", err)
		return
	}

	ctx.JSON(http.StatusOK, NewUserResponse(u, h.avatars.Store))
}

func (h *Handler) ChangePassword(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req ChangePasswordRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	passwordHash, err := util.HashPassword(req.NewPassword)
	if errors.Is(err, util.ErrPasswordTooLong) {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "hash password", err)
		return
	}

	u, err := h.users.GetByID(ctx.Request.Context(), userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		userNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user", err)
		return
	}

	match, err := util.PasswordMatches(u.PasswordHash, req.CurrentPassword)
	if err != nil {
		handlers.InternalError(ctx, "compare password", err)
		return
	}
	if !match {
		handlers.Error(ctx, http.StatusForbidden, "current password is incorrect")
		return
	}

	err = h.users.SetPasswordHash(ctx.Request.Context(), userID, passwordHash)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		userNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "set password", err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

func (h *Handler) SetExternalAccount(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req ExternalAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	iban, err := req.toIBAN()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	u, err := h.users.SetExternalIBAN(ctx.Request.Context(), userID, iban)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		userNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "set external iban", err)
		return
	}

	ctx.JSON(http.StatusOK, NewUserResponse(u, h.avatars.Store))
}

// @Tags users
// @Param body body avatar.UploadRequest true "avatar content type and size in bytes (max 1 MiB)"
// @Success 200 {object} avatar.UploadResponse
// @Failure 400,401,500 {object} handlers.ErrorResponse
// @Router /user/me/avatar/upload-url [post]
func (h *Handler) RequestAvatarUpload(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	h.avatars.RequestUpload(ctx, avatarUploadKey(userID))
}

// @Tags users
// @Success 204
// @Failure 401,409,500 {object} handlers.ErrorResponse
// @Router /user/me/avatar/uploaded [post]
func (h *Handler) ConfirmAvatarUpload(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	h.avatars.ConfirmUpload(ctx, avatarUploadKey(userID), h.swapAvatar(userID))
}

func (h *Handler) swapAvatar(userID int64) avatar.SwapFunc {
	return func(ctx context.Context, avatarID *string) (*string, error) {
		return h.users.SetAvatarID(ctx, userID, avatarID)
	}
}

func avatarUploadKey(userID int64) string {
	return "avatars/" + strconv.FormatInt(userID, 10)
}

const userNotFoundMessage = "user not found"

func userNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, userNotFoundMessage)
}
