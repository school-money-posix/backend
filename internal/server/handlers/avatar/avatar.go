// Package avatar serves the avatar upload flow shared by everything that has an avatar:
// the client asks for a presigned upload URL, puts the file into the uploads bucket,
// then confirms, and the file is copied into the public avatars bucket under a new id.
package avatar

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const UploadURLTTL = 5 * time.Minute

// SwapFunc stores the new avatar id (nil clears it) and returns the previous one.
type SwapFunc func(ctx context.Context, avatarID *string) (*string, error)

type Uploads struct {
	Store storage.Storage
	// NotFound is the 404 message for when SwapFunc returns gorm.ErrRecordNotFound, that is when
	// the avatar's owner is gone, e.g. "user not found".
	NotFound string
}

// URL returns the public URL of an avatar, or nil when there is none.
func URL(store storage.Storage, avatarID *string) *string {
	if avatarID == nil {
		return nil
	}
	url := store.PublicURL(storage.AvatarsBucket, *avatarID)
	return &url
}

// RequestUpload answers with a presigned URL for putting the file at stagingKey in the uploads bucket.
func (u Uploads) RequestUpload(ctx *gin.Context, stagingKey string) {
	var req UploadRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	uploadURL, err := u.Store.PresignPut(ctx.Request.Context(), storage.UploadsBucket, stagingKey, req.ContentType, req.Size, UploadURLTTL)
	if err != nil {
		handlers.InternalError(ctx, "presign avatar upload", err)
		return
	}

	ctx.JSON(http.StatusOK, UploadResponse{UploadURL: uploadURL})
}

// ConfirmUpload moves the file at stagingKey into the avatars bucket, swaps the avatar id
// and deletes the previous avatar.
func (u Uploads) ConfirmUpload(ctx *gin.Context, stagingKey string, swap SwapFunc) {
	avatarID := util.NewID()
	err := u.Store.Copy(ctx.Request.Context(), storage.UploadsBucket, stagingKey, storage.AvatarsBucket, avatarID)
	if errors.Is(err, storage.ErrNotFound) {
		handlers.Error(ctx, http.StatusConflict, "avatar file is not uploaded")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "copy avatar", err)
		return
	}

	oldAvatarID, err := swap(ctx.Request.Context(), &avatarID)
	if err != nil {
		u.deleteObject(ctx.Request.Context(), storage.AvatarsBucket, avatarID)
		u.swapFailed(ctx, "set avatar id", err)
		return
	}

	u.DeleteFile(ctx.Request.Context(), oldAvatarID)
	u.deleteObject(ctx.Request.Context(), storage.UploadsBucket, stagingKey)

	ctx.Status(http.StatusNoContent)
}

// Delete clears the avatar id and deletes the avatar file.
func (u Uploads) Delete(ctx *gin.Context, swap SwapFunc) {
	oldAvatarID, err := swap(ctx.Request.Context(), nil)
	if err != nil {
		u.swapFailed(ctx, "clear avatar id", err)
		return
	}

	u.DeleteFile(ctx.Request.Context(), oldAvatarID)

	ctx.Status(http.StatusNoContent)
}

// DeleteFile removes an avatar file, if any. Storage errors are only logged: the id is
// already gone, so a leftover file is harmless.
func (u Uploads) DeleteFile(ctx context.Context, avatarID *string) {
	if avatarID != nil {
		u.deleteObject(ctx, storage.AvatarsBucket, *avatarID)
	}
}

func (u Uploads) swapFailed(ctx *gin.Context, msg string, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, u.NotFound)
		return
	}
	handlers.InternalError(ctx, msg, err)
}

func (u Uploads) deleteObject(ctx context.Context, bucket, key string) {
	if err := u.Store.Delete(ctx, bucket, key); err != nil {
		slog.WarnContext(ctx, "delete object", "bucket", bucket, "key", key, "error", err)
	}
}
