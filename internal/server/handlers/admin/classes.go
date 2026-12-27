package admin

import (
	"net/http"

	adminrepo "school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

// @Tags admin
// @Param search query string false "part of the class name, school, or the treasurer's name or e-mail" maxlength(100)
// @Param status query string false "only active or only blocked classes" Enums(active, blocked)
// @Param limit query int false "page size" default(20) minimum(1) maximum(100)
// @Param offset query int false "number of classes to skip" default(0) minimum(0)
// @Success 200 {object} ClassesResponse
// @Failure 400,401,403,500 {object} handlers.ErrorResponse
// @Router /admin/classes [get]
func (h *Handler) ListClasses(ctx *gin.Context) {
	var query ClassesQuery
	if err := ctx.ShouldBindQuery(&query); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	list, err := h.admin.ListClasses(ctx.Request.Context(), adminrepo.ListClassesParams{
		Search: query.Search,
		Status: adminrepo.Status(query.Status),
		Limit:  query.Limit,
		Offset: query.Offset,
	})
	if err != nil {
		handlers.InternalError(ctx, "list classes", err)
		return
	}

	ctx.JSON(http.StatusOK, newClassesResponse(list, h.store))
}

// @Tags admin
// @Param id path int true "class id"
// @Param body body ReasonRequest true "reason of the block, max 1000 characters"
// @Success 204
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "already blocked"
// @Router /admin/classes/{id}/block [post]
func (h *Handler) BlockClass(ctx *gin.Context) {
	h.changeBlock(ctx, "class", h.admin.BlockClass)
}

// @Tags admin
// @Param id path int true "class id"
// @Param body body ReasonRequest true "reason of lifting the block, max 1000 characters"
// @Success 204
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "not blocked"
// @Router /admin/classes/{id}/unblock [post]
func (h *Handler) UnblockClass(ctx *gin.Context) {
	h.changeBlock(ctx, "class", h.admin.UnblockClass)
}
