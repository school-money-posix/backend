package fundraisers

import (
	"errors"
	"net/http"

	"school-money-posix/backend/internal/database/fundraiser"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {object} FundraiserResponse "closed for good; what was left in the account went back to the payers in proportion to what they paid"
// @Failure 401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "fundraiser is closed or blocked"
// @Router /fundraisers/{id}/close [post]
func (h *Handler) Close(ctx *gin.Context) {
	fundraiserOfUser, userID, ok := h.fundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	closed, err := h.fundraisers.Close(ctx.Request.Context(), fundraiserOfUser.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fundraiserNotFound(ctx)
		return
	}
	if errors.Is(err, fundraiser.ErrClosed) || errors.Is(err, fundraiser.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "close fundraiser", err)
		return
	}

	ctx.JSON(http.StatusOK, NewFundraiserResponse(closed, userID, h.logos.Store))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {array} ClosingRefundPreviewResponse "what each payer would get back for each child if the treasurer closed the fundraiser now"
// @Failure 401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "fundraiser is closed or blocked"
// @Router /fundraisers/{id}/closing-refunds/preview [get]
func (h *Handler) PreviewClosingRefunds(ctx *gin.Context) {
	openFundraiser, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	previews, err := h.fundraisers.PreviewClosingRefunds(ctx.Request.Context(), openFundraiser.ID)
	if err != nil {
		handlers.InternalError(ctx, "preview closing refunds of fundraiser", err)
		return
	}

	response := make([]ClosingRefundPreviewResponse, 0, len(previews))
	for i := range previews {
		response = append(response, NewClosingRefundPreviewResponse(&previews[i], h.logos.Store))
	}
	ctx.JSON(http.StatusOK, response)
}

func (h *Handler) openFundraiserOfTreasurer(ctx *gin.Context) (*fundraisermodel.Fundraiser, bool) {
	fundraiserOfUser, _, ok := h.fundraiserOfTreasurer(ctx)
	if !ok {
		return nil, false
	}
	if fundraiserOfUser.ClosedAt != nil {
		handlers.Error(ctx, http.StatusConflict, fundraiser.ErrClosed.Error())
		return nil, false
	}
	if fundraiserOfUser.IsBlocked {
		handlers.Error(ctx, http.StatusConflict, fundraiser.ErrBlocked.Error())
		return nil, false
	}
	return fundraiserOfUser, true
}
