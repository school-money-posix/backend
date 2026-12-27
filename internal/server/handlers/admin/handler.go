package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	adminrepo "school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const basePath = "/admin"

type adminStore interface {
	ListUsers(ctx context.Context, params adminrepo.ListUsersParams) (*adminrepo.UserList, error)
	GetUser(ctx context.Context, id int64) (*adminrepo.UserDetails, error)
	BlockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error)
	UnblockUser(ctx context.Context, userID, adminID int64, reason string) (*model.UserBlock, error)
	ListClasses(ctx context.Context, params adminrepo.ListClassesParams) (*adminrepo.ClassList, error)
	BlockClass(ctx context.Context, classID, adminID int64, reason string) error
	UnblockClass(ctx context.Context, classID, adminID int64, reason string) error
	ListFundraisers(ctx context.Context, params adminrepo.ListFundraisersParams) (*adminrepo.FundraiserList, error)
	BlockFundraiser(ctx context.Context, fundraiserID, adminID int64, reason string) error
	UnblockFundraiser(ctx context.Context, fundraiserID, adminID int64, reason string) error
}

type Handler struct {
	admin adminStore
	store storage.Storage
}

func NewHandler(admin adminStore, store storage.Storage) *Handler {
	return &Handler{admin: admin, store: store}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath, middleware.RequireRole(model.RoleAdmin))
	g.GET("/users", h.ListUsers)
	g.GET("/users/:id", h.GetUser)
	g.POST("/users/:id/block", h.BlockUser)
	g.POST("/users/:id/unblock", h.UnblockUser)
	g.GET("/classes", h.ListClasses)
	g.POST("/classes/:id/block", h.BlockClass)
	g.POST("/classes/:id/unblock", h.UnblockClass)
	g.GET("/fundraisers", h.ListFundraisers)
	g.POST("/fundraisers/:id/block", h.BlockFundraiser)
	g.POST("/fundraisers/:id/unblock", h.UnblockFundraiser)
}

// @Tags admin
// @Param search query string false "part of the first name, last name or e-mail" maxlength(100)
// @Param status query string false "only active or only blocked users" Enums(active, blocked)
// @Param limit query int false "page size" default(20) minimum(1) maximum(100)
// @Param offset query int false "number of users to skip" default(0) minimum(0)
// @Success 200 {object} UsersResponse
// @Failure 400,401,403,500 {object} handlers.ErrorResponse
// @Router /admin/users [get]
func (h *Handler) ListUsers(ctx *gin.Context) {
	var query UsersQuery
	if err := ctx.ShouldBindQuery(&query); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	list, err := h.admin.ListUsers(ctx.Request.Context(), adminrepo.ListUsersParams{
		Search: query.Search,
		Status: adminrepo.Status(query.Status),
		Limit:  query.Limit,
		Offset: query.Offset,
	})
	if err != nil {
		handlers.InternalError(ctx, "list users", err)
		return
	}

	ctx.JSON(http.StatusOK, newUsersResponse(list, h.store))
}

// @Tags admin
// @Param id path int true "user id"
// @Success 200 {object} UserDetailsResponse
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Router /admin/users/{id} [get]
func (h *Handler) GetUser(ctx *gin.Context) {
	userID, ok := idParam(ctx, "user")
	if !ok {
		return
	}

	details, err := h.admin.GetUser(ctx.Request.Context(), userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "user not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user", err)
		return
	}

	ctx.JSON(http.StatusOK, newUserDetailsResponse(details, h.store))
}

// @Tags admin
// @Param id path int true "user id"
// @Param body body ReasonRequest true "reason of the block, max 1000 characters"
// @Success 204
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "already blocked"
// @Router /admin/users/{id}/block [post]
func (h *Handler) BlockUser(ctx *gin.Context) {
	h.changeBlock(ctx, "user", func(ctx context.Context, userID, adminID int64, reason string) error {
		_, err := h.admin.BlockUser(ctx, userID, adminID, reason)
		return err
	})
}

// @Tags admin
// @Param id path int true "user id"
// @Param body body ReasonRequest true "reason of lifting the block, max 1000 characters"
// @Success 204
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "not blocked"
// @Router /admin/users/{id}/unblock [post]
func (h *Handler) UnblockUser(ctx *gin.Context) {
	h.changeBlock(ctx, "user", func(ctx context.Context, userID, adminID int64, reason string) error {
		_, err := h.admin.UnblockUser(ctx, userID, adminID, reason)
		return err
	})
}

func (h *Handler) changeBlock(ctx *gin.Context, resource string, change func(ctx context.Context, id, adminID int64, reason string) error) {
	adminID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, ok := idParam(ctx, resource)
	if !ok {
		return
	}
	var req ReasonRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	reason, err := req.toReason()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	err = change(ctx.Request.Context(), id, adminID, reason)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		handlers.Error(ctx, http.StatusNotFound, resource+" not found")
	case errors.Is(err, adminrepo.ErrUserIsAdmin):
		handlers.Error(ctx, http.StatusForbidden, err.Error())
	case errors.Is(err, adminrepo.ErrAlreadyBlocked), errors.Is(err, adminrepo.ErrNotBlocked), errors.Is(err, fundraiser.ErrClosed):
		handlers.Error(ctx, http.StatusConflict, err.Error())
	case err != nil:
		handlers.InternalError(ctx, "change block of "+resource, err)
	default:
		ctx.Status(http.StatusNoContent)
	}
}

func idParam(ctx *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil || id < 1 {
		handlers.Error(ctx, http.StatusBadRequest, "invalid "+name+" id")
		return 0, false
	}
	return id, true
}
