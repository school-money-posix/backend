package users

import (
	"net/http"

	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

type Handler struct{}

func NewHandler() *Handler {
	return &Handler{}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	r.GET("/me", h.Me)
}

func (h *Handler) Me(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, NewUserResponse(middleware.CurrentUser(ctx)))
}
