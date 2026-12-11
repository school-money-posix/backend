package avatar

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	basePath     = "/user/me/avatar"
	uploadURLTTL = 5 * time.Minute
)

var extensions = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
}

type userStore interface {
	GetByID(ctx context.Context, id int64) (*model.User, error)
	SetAvatarID(ctx context.Context, id int64, avatarID string) error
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
	g.POST("/upload-url", h.RequestUpload)
	g.POST("/uploaded", h.NotifyUploaded)
}

// @Tags avatar
// @Param body body UploadRequest true "avatar content type"
// @Success 200 {object} UploadResponse
// @Failure 400,401,500 {object} handlers.ErrorResponse
// @Router /user/me/avatar/upload-url [post]
func (h *Handler) RequestUpload(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req UploadRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	ext, ok := extensions[req.ContentType]
	if !ok {
		handlers.Error(ctx, http.StatusBadRequest, "unsupported content type")
		return
	}

	avatarID := newID() + "." + ext
	if err := h.users.SetAvatarID(ctx.Request.Context(), userID, avatarID); err != nil {
		handlers.InternalError(ctx, "set avatar id", err)
		return
	}

	uploadURL, err := h.store.PresignPut(ctx.Request.Context(), avatarID, req.ContentType, uploadURLTTL)
	if err != nil {
		handlers.InternalError(ctx, "presign avatar upload", err)
		return
	}

	ctx.JSON(http.StatusOK, UploadResponse{UploadURL: uploadURL})
}

// @Tags avatar
// @Success 200 {object} UploadedResponse
// @Failure 400,401,404,409,500 {object} handlers.ErrorResponse
// @Router /user/me/avatar/uploaded [post]
func (h *Handler) NotifyUploaded(ctx *gin.Context) {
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
	if u.AvatarID == nil {
		handlers.Error(ctx, http.StatusBadRequest, "avatar upload was not requested")
		return
	}

	exists, err := h.store.Exists(ctx.Request.Context(), *u.AvatarID)
	if err != nil {
		handlers.InternalError(ctx, "check avatar file", err)
		return
	}
	if !exists {
		handlers.Error(ctx, http.StatusConflict, "avatar file is not uploaded")
		return
	}

	ctx.JSON(http.StatusOK, UploadedResponse{AvatarURL: h.store.PublicURL(*u.AvatarID)})
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
