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
	Update(ctx context.Context, c *model.Child) error
	Delete(ctx context.Context, id int64) (*string, error)
}

type Handler struct {
	children childStore
	store    storage.Storage
	avatars  avatar.Uploads
}

func NewHandler(children childStore, store storage.Storage) *Handler {
	return &Handler{children: children, store: store, avatars: avatar.Uploads{Store: store}}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.DELETE("/:id", h.Delete)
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

	ctx.JSON(http.StatusCreated, NewChildResponse(created, h.store))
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
		resp = append(resp, NewChildResponse(&list[i], h.store))
	}
	ctx.JSON(http.StatusOK, resp)
}

// @Tags children
// @Param id path int true "child id"
// @Success 200 {object} ChildResponse
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id} [get]
func (h *Handler) Get(ctx *gin.Context) {
	c, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	ctx.JSON(http.StatusOK, NewChildResponse(c, h.store))
}

// @Tags children
// @Param id path int true "child id"
// @Param body body ChildRequest true "child; birthDate is YYYY-MM-DD and not in the future"
// @Success 200 {object} ChildResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id} [put]
func (h *Handler) Update(ctx *gin.Context) {
	c, ok := h.childOfCurrentUser(ctx)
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

	c.FirstName, c.LastName, c.BirthDate = changed.FirstName, changed.LastName, changed.BirthDate
	err = h.children.Update(ctx.Request.Context(), c)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "child not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "update child", err)
		return
	}

	ctx.JSON(http.StatusOK, NewChildResponse(c, h.store))
}

// @Tags children
// @Param id path int true "child id"
// @Success 204
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /children/{id} [delete]
func (h *Handler) Delete(ctx *gin.Context) {
	c, ok := h.childOfCurrentUser(ctx)
	if !ok {
		return
	}

	avatarID, err := h.children.Delete(ctx.Request.Context(), c.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "child not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "delete child", err)
		return
	}

	h.avatars.DeleteFile(ctx.Request.Context(), avatarID)
	ctx.Status(http.StatusNoContent)
}

// childOfCurrentUser loads the Child from the :id path parameter. It answers 404 when the
// current user is not its Parent, so Child ids cannot be probed, and returns false after
// writing any error response.
func (h *Handler) childOfCurrentUser(ctx *gin.Context) (*model.Child, bool) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return nil, false
	}

	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, "child not found")
		return nil, false
	}

	c, err := h.children.GetForParent(ctx.Request.Context(), id, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "child not found")
		return nil, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get child", err)
		return nil, false
	}
	return c, true
}
