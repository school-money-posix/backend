package children

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const basePath = "/children"

type childStore interface {
	Create(ctx context.Context, parentID int64, c model.Child) (*model.Child, error)
	ListByParent(ctx context.Context, parentID int64) ([]model.Child, error)
	GetForParent(ctx context.Context, id, parentID int64) (*model.Child, error)
	SetDetails(ctx context.Context, id int64, details model.Child) error
	Delete(ctx context.Context, id int64) (*string, error)
	AddParent(ctx context.Context, childID, userID int64) error
	SetAvatarID(ctx context.Context, id int64, avatarID *string) (*string, error)
}

type userStore interface {
	GetByEmail(ctx context.Context, email string) (*model.User, error)
}

type Handler struct {
	children childStore
	users    userStore
	avatars  avatar.Uploads
}

func NewHandler(children childStore, users userStore, store storage.Storage) *Handler {
	return &Handler{children: children, users: users, avatars: avatar.Uploads{Store: store, NotFound: childNotFoundMessage}}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.DELETE("/:id", h.Delete)
	g.POST("/:id/parents", h.AddParent)
	g.POST("/:id/avatar/upload-url", h.RequestAvatarUpload)
	g.POST("/:id/avatar/uploaded", h.ConfirmAvatarUpload)
	g.DELETE("/:id/avatar", h.DeleteAvatar)
}

// @Tags children
// @Param body body ChildRequest true "child; birthDate is YYYY-MM-DD and not in the future"
// @Success 201 {object} ChildResponse
// @Failure 400,401,500 {object} handlers.ErrorResponse
// @Router /children [post]
func (h *Handler) Create(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req ChildRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	newChild, err := req.toChild(time.Now())
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.children.Create(ctx.Request.Context(), userID, newChild)
	if err != nil {
		handlers.InternalError(ctx, "create child", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewChildResponse(created, h.avatars.Store))
}

// @Tags children
// @Success 200 {array} ChildResponse "children of the current user, without parents"
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /children [get]
func (h *Handler) List(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	list, err := h.children.ListByParent(ctx.Request.Context(), userID)
	if err != nil {
		handlers.InternalError(ctx, "list children", err)
		return
	}

	resp := make([]ChildResponse, 0, len(list))
	for i := range list {
		resp = append(resp, NewChildResponse(&list[i], h.avatars.Store))
	}
	ctx.JSON(http.StatusOK, resp)
}

// @Tags children
// @Param id path int true "child id"
// @Success 200 {object} ChildResponse
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id} [get]
func (h *Handler) Get(ctx *gin.Context) {
	c, _, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	ctx.JSON(http.StatusOK, NewChildResponse(c, h.avatars.Store))
}

// @Tags children
// @Param id path int true "child id"
// @Param body body ChildRequest true "child; birthDate is YYYY-MM-DD and not in the future"
// @Success 200 {object} ChildResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id} [put]
func (h *Handler) Update(ctx *gin.Context) {
	c, _, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	var req ChildRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	changed, err := req.toChild(time.Now())
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	err = h.children.SetDetails(ctx.Request.Context(), c.ID, changed)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		childNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "update child", err)
		return
	}
	c.FirstName, c.LastName, c.BirthDate = changed.FirstName, changed.LastName, changed.BirthDate

	ctx.JSON(http.StatusOK, NewChildResponse(c, h.avatars.Store))
}

// @Tags children
// @Param id path int true "child id"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id} [delete]
func (h *Handler) Delete(ctx *gin.Context) {
	c, _, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	avatarID, err := h.children.Delete(ctx.Request.Context(), c.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		childNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "delete child", err)
		return
	}

	h.avatars.DeleteFile(ctx.Request.Context(), avatarID)
	ctx.Status(http.StatusNoContent)
}

// @Tags children
// @Param id path int true "child id"
// @Param body body AddParentRequest true "e-mail of a registered user"
// @Success 204
// @Failure 400,401,404,409,500 {object} handlers.ErrorResponse
// @Router /children/{id}/parents [post]
func (h *Handler) AddParent(ctx *gin.Context) {
	c, _, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	var req AddParentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	u, err := h.users.GetByEmail(ctx.Request.Context(), req.Email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user by email", err)
		return
	}

	err = h.children.AddParent(ctx.Request.Context(), c.ID, u.ID)
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		handlers.Error(ctx, http.StatusConflict, "user is already a parent of this child")
		return
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		childNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "add parent", err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

// @Tags children
// @Param id path int true "child id"
// @Param body body avatar.UploadRequest true "avatar content type and size in bytes (max 1 MiB)"
// @Success 200 {object} avatar.UploadResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id}/avatar/upload-url [post]
func (h *Handler) RequestAvatarUpload(ctx *gin.Context) {
	c, userID, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	h.avatars.RequestUpload(ctx, avatarUploadKey(c.ID, userID))
}

// @Tags children
// @Param id path int true "child id"
// @Success 204
// @Failure 401,404,409,500 {object} handlers.ErrorResponse
// @Router /children/{id}/avatar/uploaded [post]
func (h *Handler) ConfirmAvatarUpload(ctx *gin.Context) {
	c, userID, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	h.avatars.ConfirmUpload(ctx, avatarUploadKey(c.ID, userID), h.swapAvatar(c.ID))
}

// @Tags children
// @Param id path int true "child id"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id}/avatar [delete]
func (h *Handler) DeleteAvatar(ctx *gin.Context) {
	c, _, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	h.avatars.Delete(ctx, h.swapAvatar(c.ID))
}

func (h *Handler) swapAvatar(childID int64) avatar.SwapFunc {
	return func(ctx context.Context, avatarID *string) (*string, error) {
		return h.children.SetAvatarID(ctx, childID, avatarID)
	}
}

// avatarUploadKey is where a Parent's new avatar for a Child waits in the uploads bucket until it
// is confirmed. Each Parent has their own key, so one cannot confirm the other's upload, and the
// "child-avatars/" prefix keeps it apart from User avatars, staged under "avatars/".
func avatarUploadKey(childID, parentID int64) string {
	return "child-avatars/" + strconv.FormatInt(childID, 10) + "/" + strconv.FormatInt(parentID, 10)
}

// childOfCurrentUser loads the Child from the :id path parameter and returns it with the current
// user's id. It answers 404 when the current user is not its Parent, so Child ids cannot be
// probed, and returns false after writing any error response.
func (h *Handler) childOfCurrentUser(ctx *gin.Context) (*model.Child, int64, bool) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return nil, 0, false
	}

	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		childNotFound(ctx)
		return nil, 0, false
	}

	c, err := h.children.GetForParent(ctx.Request.Context(), id, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		childNotFound(ctx)
		return nil, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get child", err)
		return nil, 0, false
	}
	return c, userID, true
}

const childNotFoundMessage = "child not found"

func childNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, childNotFoundMessage)
}
