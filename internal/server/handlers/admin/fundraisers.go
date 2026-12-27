package admin

import (
	"net/http"

	adminrepo "school-money-posix/backend/internal/database/admin"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

// @Tags admin
// @Param search query string false "part of the goal or class name" maxlength(100)
// @Param status query string false "only open, only closed or only blocked fundraisers" Enums(open, closed, blocked)
// @Param limit query int false "page size" default(20) minimum(1) maximum(100)
// @Param offset query int false "number of fundraisers to skip" default(0) minimum(0)
// @Success 200 {object} FundraisersResponse
// @Failure 400,401,403,500 {object} handlers.ErrorResponse
// @Router /admin/fundraisers [get]
func (h *Handler) ListFundraisers(ctx *gin.Context) {
	var query FundraisersQuery
	if err := ctx.ShouldBindQuery(&query); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	list, err := h.admin.ListFundraisers(ctx.Request.Context(), adminrepo.ListFundraisersParams{
		Search: query.Search,
		Status: fundraisermodel.Status(query.Status),
		Limit:  query.Limit,
		Offset: query.Offset,
	})
	if err != nil {
		handlers.InternalError(ctx, "list fundraisers", err)
		return
	}

	ctx.JSON(http.StatusOK, newFundraisersResponse(list, h.store))
}

// @Tags admin
// @Param id path int true "fundraiser id"
// @Param body body ReasonRequest true "reason of the block, max 1000 characters"
// @Success 204
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "already blocked, or the fundraiser is closed"
// @Router /admin/fundraisers/{id}/block [post]
func (h *Handler) BlockFundraiser(ctx *gin.Context) {
	h.changeBlock(ctx, "fundraiser", h.admin.BlockFundraiser)
}

// @Tags admin
// @Param id path int true "fundraiser id"
// @Param body body ReasonRequest true "reason of lifting the block, max 1000 characters"
// @Success 204
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "not blocked, also when only its class or treasurer is blocked"
// @Router /admin/fundraisers/{id}/unblock [post]
func (h *Handler) UnblockFundraiser(ctx *gin.Context) {
	h.changeBlock(ctx, "fundraiser", h.admin.UnblockFundraiser)
}
