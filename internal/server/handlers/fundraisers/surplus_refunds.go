package fundraisers

import (
	"net/http"

	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
)

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {array} SurplusRefundPreviewResponse "what each payer would get back for each child if the treasurer closed the fundraiser now"
// @Failure 401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "fundraiser is closed"
// @Router /fundraisers/{id}/surplus-refunds/preview [get]
func (h *Handler) PreviewSurplusRefunds(ctx *gin.Context) {
	openFundraiser, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	previews, err := h.fundraisers.PreviewSurplusRefunds(ctx.Request.Context(), openFundraiser.ID)
	if err != nil {
		handlers.InternalError(ctx, "preview surplus refunds of fundraiser", err)
		return
	}

	response := make([]SurplusRefundPreviewResponse, 0, len(previews))
	for i := range previews {
		response = append(response, NewSurplusRefundPreviewResponse(&previews[i], h.logos.Store))
	}
	ctx.JSON(http.StatusOK, response)
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {array} SurplusRefundResponse "what each payer got back for each child when the fundraiser was closed; empty while it is open"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/surplus-refunds [get]
func (h *Handler) ListSurplusRefunds(ctx *gin.Context) {
	fundraiserOfUser, _, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}

	refunds, err := h.fundraisers.ListSurplusRefunds(ctx.Request.Context(), fundraiserOfUser.ID)
	if err != nil {
		handlers.InternalError(ctx, "list surplus refunds of fundraiser", err)
		return
	}

	response := make([]SurplusRefundResponse, 0, len(refunds))
	for i := range refunds {
		response = append(response, NewSurplusRefundResponse(&refunds[i], h.logos.Store))
	}
	ctx.JSON(http.StatusOK, response)
}
