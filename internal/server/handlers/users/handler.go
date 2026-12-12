package users

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	basePath           = "/user"
	avatarUploadURLTTL = 5 * time.Minute
)

type userStore interface {
	GetByID(ctx context.Context, id int64) (*model.User, error)
	SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error)
}

type Handler struct {
	users userStore
	store storage.Storage
}

func NewHandler(users userStore, store storage.Storage) *Handler {
	return &Handler{users: users, store: store}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("/me", h.Me)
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

	oldAvatarID, err := h.users.SetAvatarID(ctx.Request.Context(), userID, nil)
	if err != nil {
		handlers.InternalError(ctx, "clear avatar id", err)
		return
	}

	if oldAvatarID != nil {
		h.deleteObject(ctx.Request.Context(), storage.AvatarsBucket, *oldAvatarID)
	}

	ctx.Status(http.StatusNoContent)
}

func (h *Handler) Me(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	u, err := h.users.GetByID(ctx.Request.Context(), userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user", err)
		return
	}

	ctx.JSON(http.StatusOK, NewUserResponse(u, h.store))
}

// @Tags users
// @Param body body AvatarUploadRequest true "avatar content type and size in bytes (max 1 MiB)"
// @Success 200 {object} AvatarUploadResponse
// @Failure 400,401,500 {object} handlers.ErrorResponse
// @Router /user/me/avatar/upload-url [post]
func (h *Handler) RequestAvatarUpload(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req AvatarUploadRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	uploadURL, err := h.store.PresignPut(ctx.Request.Context(), storage.UploadsBucket, avatarUploadKey(userID), req.ContentType, req.Size, avatarUploadURLTTL)
	if err != nil {
		handlers.InternalError(ctx, "presign avatar upload", err)
		return
	}

	ctx.JSON(http.StatusOK, AvatarUploadResponse{UploadURL: uploadURL})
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

	uploadKey := avatarUploadKey(userID)
	avatarID := util.NewID()
	err := h.store.Copy(ctx.Request.Context(), storage.UploadsBucket, uploadKey, storage.AvatarsBucket, avatarID)
	if errors.Is(err, storage.ErrNotFound) {
		handlers.Error(ctx, http.StatusConflict, "avatar file is not uploaded")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "copy avatar", err)
		return
	}

	oldAvatarID, err := h.users.SetAvatarID(ctx.Request.Context(), userID, &avatarID)
	if err != nil {
		h.deleteObject(ctx.Request.Context(), storage.AvatarsBucket, avatarID)
		handlers.InternalError(ctx, "set avatar id", err)
		return
	}

	if oldAvatarID != nil {
		h.deleteObject(ctx.Request.Context(), storage.AvatarsBucket, *oldAvatarID)
	}
	h.deleteObject(ctx.Request.Context(), storage.UploadsBucket, uploadKey)

	ctx.Status(http.StatusNoContent)
}

func (h *Handler) deleteObject(ctx context.Context, bucket, key string) {
	if err := h.store.Delete(ctx, bucket, key); err != nil {
		slog.WarnContext(ctx, "delete object", "bucket", bucket, "key", key, "error", err)
	}
}

func avatarUploadKey(userID int64) string {
	return "avatars/" + strconv.FormatInt(userID, 10)
}
