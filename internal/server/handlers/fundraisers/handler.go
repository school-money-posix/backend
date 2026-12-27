package fundraisers

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"school-money-posix/backend/internal/database/class"
	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const basePath = "/fundraisers"

type fundraiserStore interface {
	Create(ctx context.Context, f fundraisermodel.Fundraiser) (*fundraisermodel.Fundraiser, error)
	ListForUser(ctx context.Context, userID int64) ([]fundraisermodel.Fundraiser, error)
	GetForUser(ctx context.Context, id, userID int64) (*fundraisermodel.Fundraiser, error)
	Update(ctx context.Context, id int64, details fundraisermodel.Fundraiser) (*fundraisermodel.Fundraiser, error)
	ListChildren(ctx context.Context, id int64) ([]fundraiser.Child, error)
	SetLogoID(ctx context.Context, id int64, logoID *string) (*string, error)
	Pay(ctx context.Context, params fundraiser.PayParams) (*fundraiser.PayResult, error)
	ListPayments(ctx context.Context, id int64) ([]fundraiser.PaymentWithPayer, error)
	Withdraw(ctx context.Context, params fundraiser.WithdrawParams) (*fundraiser.WithdrawResult, error)
	CreatePayout(ctx context.Context, params fundraiser.PayoutParams) (*fundraisermodel.Payout, error)
	CreateReturn(ctx context.Context, params fundraiser.PayoutParams) (*fundraisermodel.Payout, error)
	ListPayouts(ctx context.Context, id int64) ([]fundraisermodel.Payout, error)
	PreviewClosingRefunds(ctx context.Context, id int64) ([]fundraiser.ClosingRefundPreview, error)
	Close(ctx context.Context, id int64) (*fundraisermodel.Fundraiser, error)
	CreateInvoice(ctx context.Context, invoice fundraisermodel.Invoice) (*fundraisermodel.Invoice, error)
	ListInvoices(ctx context.Context, fundraiserID int64) ([]fundraisermodel.Invoice, error)
	GetInvoice(ctx context.Context, fundraiserID, invoiceID int64) (*fundraisermodel.Invoice, error)
}

type classStore interface {
	GetForUser(ctx context.Context, id, userID int64) (*model.Class, error)
}

type Handler struct {
	fundraisers fundraiserStore
	classes     classStore
	logos       avatar.Uploads
}

func NewHandler(fundraisers fundraiserStore, classes classStore, store storage.Storage) *Handler {
	return &Handler{
		fundraisers: fundraisers,
		classes:     classes,
		logos:       avatar.Uploads{Store: store, NotFound: fundraiserNotFoundMessage},
	}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("", h.List)
	g.POST("", h.Create)
	g.GET("/:id", h.Get)
	g.PUT("/:id", h.Update)
	g.POST("/:id/logo/upload-url", h.RequestLogoUpload)
	g.POST("/:id/logo/uploaded", h.ConfirmLogoUpload)
	g.DELETE("/:id/logo", h.DeleteLogo)
	g.GET("/:id/payments", h.ListPayments)
	g.POST("/:id/payments", h.Pay)
	g.POST("/:id/children/:childId/withdraw", h.Withdraw)
	g.GET("/:id/payouts", h.ListPayouts)
	g.POST("/:id/payouts", h.CreatePayout)
	g.POST("/:id/returns", h.CreateReturn)
	g.GET("/:id/closing-refunds/preview", h.PreviewClosingRefunds)
	g.POST("/:id/close", h.Close)
	g.GET("/:id/invoices", h.ListInvoices)
	g.POST("/:id/invoices", h.CreateInvoice)
	g.POST("/:id/invoices/upload-url", h.RequestInvoiceUpload)
	g.GET("/:id/invoices/:invoiceId/download-url", h.GetInvoiceDownload)
}

// @Tags fundraisers
// @Param body body CreateFundraiserRequest true "fundraiser of a class of the current treasurer; dates are YYYY-MM-DD and amountPerChild is in grosze"
// @Success 201 {object} FundraiserResponse
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "class is blocked"
// @Router /fundraisers [post]
func (h *Handler) Create(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req CreateFundraiserRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	newFundraiser, err := req.toFundraiser()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	c, err := h.classes.GetForUser(ctx.Request.Context(), req.ClassID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "class not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get class", err)
		return
	}
	if c.TreasurerID != userID {
		onlyTreasurer(ctx)
		return
	}
	if c.IsBlocked {
		handlers.Error(ctx, http.StatusConflict, class.ErrBlocked.Error())
		return
	}
	newFundraiser.ClassID = c.ID

	created, err := h.fundraisers.Create(ctx.Request.Context(), newFundraiser)
	if err != nil {
		handlers.InternalError(ctx, "create fundraiser", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewFundraiserResponse(created, userID, h.logos.Store))
}

// @Tags fundraisers
// @Success 200 {array} FundraiserResponse "fundraisers of the classes of the current user, newest first"
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /fundraisers [get]
func (h *Handler) List(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	list, err := h.fundraisers.ListForUser(ctx.Request.Context(), userID)
	if err != nil {
		handlers.InternalError(ctx, "list fundraisers", err)
		return
	}

	resp := make([]FundraiserResponse, 0, len(list))
	for i := range list {
		resp = append(resp, NewFundraiserResponse(&list[i], userID, h.logos.Store))
	}
	ctx.JSON(http.StatusOK, resp)
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {object} FundraiserDetailsResponse "fundraiser with every approved child of its class and how much was paid for it"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id} [get]
func (h *Handler) Get(ctx *gin.Context) {
	f, userID, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}

	children, err := h.fundraisers.ListChildren(ctx.Request.Context(), f.ID)
	if err != nil {
		handlers.InternalError(ctx, "list children of fundraiser", err)
		return
	}

	ctx.JSON(http.StatusOK, NewFundraiserDetailsResponse(f, children, userID, h.logos.Store))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body FundraiserRequest true "dates are YYYY-MM-DD and amountPerChild is in grosze"
// @Success 200 {object} FundraiserResponse
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "fundraiser is closed or blocked"
// @Router /fundraisers/{id} [put]
func (h *Handler) Update(ctx *gin.Context) {
	f, userID, ok := h.fundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	var req FundraiserRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	changed, err := req.toFundraiser()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.fundraisers.Update(ctx.Request.Context(), f.ID, changed)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fundraiserNotFound(ctx)
		return
	}
	if errors.Is(err, fundraiser.ErrClosed) || errors.Is(err, fundraiser.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "update fundraiser", err)
		return
	}

	ctx.JSON(http.StatusOK, NewFundraiserResponse(updated, userID, h.logos.Store))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body avatar.UploadRequest true "logo content type and size in bytes (max 1 MiB)"
// @Success 200 {object} avatar.UploadResponse
// @Failure 400,401,403,404,409,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/logo/upload-url [post]
func (h *Handler) RequestLogoUpload(ctx *gin.Context) {
	f, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	h.logos.RequestUpload(ctx, logoUploadKey(f.ID))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 204
// @Failure 401,403,404,409,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/logo/uploaded [post]
func (h *Handler) ConfirmLogoUpload(ctx *gin.Context) {
	f, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	h.logos.ConfirmUpload(ctx, logoUploadKey(f.ID), h.swapLogo(f.ID))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 204
// @Failure 401,403,404,409,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/logo [delete]
func (h *Handler) DeleteLogo(ctx *gin.Context) {
	f, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	h.logos.Delete(ctx, h.swapLogo(f.ID))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body PayRequest true "child of the class and amount in grosze, at most what the child still has to pay"
// @Success 201 {object} PayResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "amount is more than the child still has to pay, or the fundraiser is closed or blocked"
// @Failure 422 {object} handlers.ErrorResponse "insufficient funds"
// @Router /fundraisers/{id}/payments [post]
func (h *Handler) Pay(ctx *gin.Context) {
	f, userID, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}

	var req PayRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	payment, err := h.fundraisers.Pay(ctx.Request.Context(), fundraiser.PayParams{
		FundraiserID: f.ID,
		ChildID:      req.ChildID,
		PaidByID:     userID,
		Amount:       req.Amount,
	})
	if errors.Is(err, fundraiser.ErrChildNotInClass) {
		handlers.Error(ctx, http.StatusNotFound, "child not found")
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fundraiserNotFound(ctx)
		return
	}
	if errors.Is(err, fundraiser.ErrAlreadyPaid) || errors.Is(err, fundraiser.ErrOverpayment) ||
		errors.Is(err, fundraiser.ErrClosed) || errors.Is(err, fundraiser.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, ledger.ErrInsufficientFunds) {
		handlers.Error(ctx, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "pay into fundraiser", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewPayResponse(payment, h.logos.Store))
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {array} PaymentResponse "who paid for which child and when, newest first; withdrawals and refunds have a negative amount"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/payments [get]
func (h *Handler) ListPayments(ctx *gin.Context) {
	f, _, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}

	list, err := h.fundraisers.ListPayments(ctx.Request.Context(), f.ID)
	if err != nil {
		handlers.InternalError(ctx, "list payments of fundraiser", err)
		return
	}

	resp := make([]PaymentResponse, 0, len(list))
	for i := range list {
		resp = append(resp, NewPaymentResponse(&list[i], h.logos.Store))
	}
	ctx.JSON(http.StatusOK, resp)
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param childId path int true "child the current user paid for"
// @Success 201 {object} WithdrawResponse "everything the current user still has paid for the child, given back to their wallet; what other parents paid stays"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "nothing to withdraw for the child, money is paid out of the fundraiser, or it is closed or blocked"
// @Router /fundraisers/{id}/children/{childId}/withdraw [post]
func (h *Handler) Withdraw(ctx *gin.Context) {
	fundraiserOfUser, userID, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}
	childID, err := strconv.ParseInt(ctx.Param("childId"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, "child not found")
		return
	}

	withdrawal, err := h.fundraisers.Withdraw(ctx.Request.Context(), fundraiser.WithdrawParams{
		FundraiserID: fundraiserOfUser.ID,
		ChildID:      childID,
		PaidByID:     userID,
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fundraiserNotFound(ctx)
		return
	}
	if errors.Is(err, fundraiser.ErrNothingToWithdraw) || errors.Is(err, fundraiser.ErrMoneyPaidOut) ||
		errors.Is(err, fundraiser.ErrClosed) || errors.Is(err, fundraiser.ErrBlocked) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "withdraw from fundraiser", err)
		return
	}

	ctx.JSON(http.StatusCreated, NewWithdrawResponse(withdrawal, h.logos.Store))
}

func (h *Handler) swapLogo(fundraiserID int64) avatar.SwapFunc {
	return func(ctx context.Context, logoID *string) (*string, error) {
		return h.fundraisers.SetLogoID(ctx, fundraiserID, logoID)
	}
}

func logoUploadKey(fundraiserID int64) string {
	return "fundraiser-logos/" + strconv.FormatInt(fundraiserID, 10)
}

func (h *Handler) fundraiserOfTreasurer(ctx *gin.Context) (*fundraisermodel.Fundraiser, int64, bool) {
	f, userID, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return nil, 0, false
	}
	if f.Class.TreasurerID != userID {
		onlyTreasurer(ctx)
		return nil, 0, false
	}
	return f, userID, true
}

func (h *Handler) fundraiserOfCurrentUser(ctx *gin.Context) (*fundraisermodel.Fundraiser, int64, bool) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return nil, 0, false
	}

	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		fundraiserNotFound(ctx)
		return nil, 0, false
	}

	f, err := h.fundraisers.GetForUser(ctx.Request.Context(), id, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fundraiserNotFound(ctx)
		return nil, 0, false
	}
	if err != nil {
		handlers.InternalError(ctx, "get fundraiser", err)
		return nil, 0, false
	}
	return f, userID, true
}

const (
	fundraiserNotFoundMessage     = "fundraiser not found"
	fundraiserAccountShortMessage = "not enough money in the fundraiser account"
)

func fundraiserNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, fundraiserNotFoundMessage)
}

func onlyTreasurer(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusForbidden, "only the treasurer can do this")
}
