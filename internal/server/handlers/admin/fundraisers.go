package admin

import (
	"net/http"

	adminrepo "school-money-posix/backend/internal/database/admin"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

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

func (h *Handler) BlockFundraiser(ctx *gin.Context) {
	h.changeBlock(ctx, "fundraiser", h.admin.BlockFundraiser)
}

func (h *Handler) UnblockFundraiser(ctx *gin.Context) {
	h.changeBlock(ctx, "fundraiser", h.admin.UnblockFundraiser)
}
