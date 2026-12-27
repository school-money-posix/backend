package fundraisers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/server/handlers"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type createPayoutFunc func(ctx context.Context, params fundraiser.PayoutParams) (*fundraisermodel.Payout, error)

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {array} PayoutResponse "payouts to the treasurer's wallet and returns from it, newest first; returns have a negative amount"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/payouts [get]
func (h *Handler) ListPayouts(ctx *gin.Context) {
	fundraiserOfUser, _, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}

	payouts, err := h.fundraisers.ListPayouts(ctx.Request.Context(), fundraiserOfUser.ID)
	if err != nil {
		handlers.InternalError(ctx, "list payouts of fundraiser", err)
		return
	}

	response := make([]PayoutResponse, 0, len(payouts))
	for i := range payouts {
		response = append(response, NewPayoutResponse(&payouts[i]))
	}
	ctx.JSON(http.StatusOK, response)
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body PayoutRequest true "amount in grosze moved from the fundraiser account to the wallet of the treasurer, and what it is for (max 140 characters)"
// @Success 201 {object} PayoutResponse
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "fundraiser is closed or blocked"
// @Failure 422 {object} handlers.ErrorResponse "not enough money in the fundraiser account"
// @Router /fundraisers/{id}/payouts [post]
func (h *Handler) CreatePayout(ctx *gin.Context) {
	h.createPayout(ctx, h.fundraisers.CreatePayout, fundraiserAccountShortMessage)
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body PayoutRequest true "amount in grosze moved from the wallet of the treasurer back to the fundraiser account, and why (max 140 characters)"
// @Success 201 {object} PayoutResponse "the amount is negative"
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "cannot return more than was paid out, or the fundraiser is closed or blocked"
// @Failure 422 {object} handlers.ErrorResponse "insufficient funds"
// @Router /fundraisers/{id}/returns [post]
func (h *Handler) CreateReturn(ctx *gin.Context) {
	h.createPayout(ctx, h.fundraisers.CreateReturn, ledger.ErrInsufficientFunds.Error())
}

func (h *Handler) createPayout(ctx *gin.Context, create createPayoutFunc, insufficientFundsMessage string) {
	fundraiserOfUser, userID, ok := h.fundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	var request PayoutRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	title := strings.TrimSpace(request.Title)
	if title == "" {
		handlers.Error(ctx, http.StatusBadRequest, "title must not be blank")
		return
	}

	payout, err := create(ctx.Request.Context(), fundraiser.PayoutParams{
		FundraiserID: fundraiserOfUser.ID,
		TreasurerID:  userID,
		Amount:       request.Amount,
		Title:        title,
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fundraiserNotFound(ctx)
		return
	}
	if errors.Is(err, fundraiser.ErrReturnExceedsPaidOut) || errors.Is(err, fundraiser.ErrClosed) || errors.Is(err, fundraiser.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, ledger.ErrInsufficientFunds) {
		handlers.Error(ctx, http.StatusUnprocessableEntity, insufficientFundsMessage)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "create payout of fundraiser", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewPayoutResponse(payout))
}
