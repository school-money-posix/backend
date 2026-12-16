package classes

import (
	"context"
	"net/http"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
)

const basePath = "/classes"

type classStore interface {
	Create(ctx context.Context, treasurerID int64, c model.Class) (*model.Class, error)
}

type Handler struct {
	classes classStore
	store   storage.Storage
}

func NewHandler(classes classStore, store storage.Storage) *Handler {
	return &Handler{classes: classes, store: store}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.POST("", h.Create)
}

func (h *Handler) Create(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req CreateClassRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	newClass, err := req.toClass()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.classes.Create(ctx.Request.Context(), userID, newClass)
	if err != nil {
		handlers.InternalError(ctx, "create class", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewClassResponse(created, userID, h.store))
}
