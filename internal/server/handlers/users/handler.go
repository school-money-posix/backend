package users

import (
	"context"
	"errors"
	"net/http"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const basePath = "/user"

type userGetter interface {
	GetByID(ctx context.Context, id int64) (*model.User, error)
}

type Handler struct {
	users userGetter
}

func NewHandler(users userGetter) *Handler {
	return &Handler{users: users}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("/me", h.Me)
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

	ctx.JSON(http.StatusOK, NewUserResponse(u))
}
