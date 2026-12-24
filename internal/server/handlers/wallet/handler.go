package wallet

import (
	"context"
	"errors"
	"net/http"
	"time"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const basePath = "/wallet"

type walletStore interface {
	Get(ctx context.Context, userID int64) (*model.Account, error)
	Deposit(ctx context.Context, userID, amount int64, title, details string) (*model.Transfer, error)
	TransferToExternalAccount(ctx context.Context, userID, amount int64, title string) (*model.Transfer, error)
	ListTransactions(ctx context.Context, userID int64, direction ledger.Direction, limit, offset int) (*wallet.Transactions, error)
}

type Handler struct {
	wallets walletStore
	now     func() time.Time
}

func NewHandler(wallets walletStore) *Handler {
	return &Handler{wallets: wallets, now: time.Now}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group(basePath)
	g.GET("", h.Get)
	g.POST("/top-up", h.TopUp)
	g.POST("/external-transfer", h.ExternalTransfer)
	g.GET("/transactions", h.ListTransactions)
}

// @Tags wallet
// @Success 200 {object} WalletResponse
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /wallet [get]
func (h *Handler) Get(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	account, err := h.wallets.Get(ctx.Request.Context(), userID)
	if h.failed(ctx, "get wallet", err) {
		return
	}

	ctx.JSON(http.StatusOK, newWalletResponse(account))
}

// @Tags wallet
// @Param body body TopUpRequest true "amount in grosze (max 10000000) and payment method"
// @Success 201 {object} TransactionResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /wallet/top-up [post]
func (h *Handler) TopUp(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req TopUpRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	transfer, err := h.wallets.Deposit(ctx.Request.Context(), userID, req.Amount, topUpTitle, req.details())
	if h.failed(ctx, "top up wallet", err) {
		return
	}

	ctx.JSON(http.StatusCreated, newTransactionResponse(*transfer, *transfer.ToAccountID, h.now()))
}

// @Tags wallet
// @Param body body ExternalTransferRequest true "amount in grosze (min 100) and optional title (max 140 characters)"
// @Success 201 {object} TransactionResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "external account is not set"
// @Failure 422 {object} handlers.ErrorResponse "insufficient funds"
// @Router /wallet/external-transfer [post]
func (h *Handler) ExternalTransfer(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req ExternalTransferRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	transfer, err := h.wallets.TransferToExternalAccount(ctx.Request.Context(), userID, req.Amount, req.transferTitle())
	if errors.Is(err, wallet.ErrNoExternalAccount) {
		handlers.Error(ctx, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, ledger.ErrInsufficientFunds) {
		handlers.Error(ctx, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if h.failed(ctx, "external transfer", err) {
		return
	}

	ctx.JSON(http.StatusCreated, newTransactionResponse(*transfer, *transfer.FromAccountID, h.now()))
}

// @Tags wallet
// @Param limit query int false "page size" default(20) minimum(1) maximum(100)
// @Param direction query string false "only incoming or outgoing transactions" Enums(in, out)
// @Param offset query int false "number of transactions to skip" default(0) minimum(0)
// @Success 200 {object} TransactionsResponse
// @Failure 400,401,404,500 {object} handlers.ErrorResponse
// @Router /wallet/transactions [get]
func (h *Handler) ListTransactions(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}

	var query TransactionsQuery
	if err := ctx.ShouldBindQuery(&query); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	page, err := h.wallets.ListTransactions(ctx.Request.Context(), userID, ledger.Direction(query.Direction), query.Limit, query.Offset)
	if h.failed(ctx, "list transactions", err) {
		return
	}

	ctx.JSON(http.StatusOK, newTransactionsResponse(page, h.now()))
}

func (h *Handler) failed(ctx *gin.Context, msg string, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "user not found")
		return true
	}
	handlers.InternalError(ctx, msg, err)
	return true
}
