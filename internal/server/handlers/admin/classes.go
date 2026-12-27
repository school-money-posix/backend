package admin

import (
	"net/http"

	adminrepo "school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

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

func (h *Handler) BlockClass(ctx *gin.Context) {
	h.changeBlock(ctx, "class", h.admin.BlockClass)
}

func (h *Handler) UnblockClass(ctx *gin.Context) {
	h.changeBlock(ctx, "class", h.admin.UnblockClass)
}
