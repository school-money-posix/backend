package fundraisers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/handlers/avatar"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const invoiceDownloadURLTTL = 5 * time.Minute

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Success 200 {array} InvoiceResponse "invoices of the fundraiser, last added first"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/invoices [get]
func (h *Handler) ListInvoices(ctx *gin.Context) {
	fundraiserOfUser, _, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}

	invoices, err := h.fundraisers.ListInvoices(ctx.Request.Context(), fundraiserOfUser.ID)
	if err != nil {
		handlers.InternalError(ctx, "list invoices of fundraiser", err)
		return
	}

	response := make([]InvoiceResponse, 0, len(invoices))
	for i := range invoices {
		response = append(response, NewInvoiceResponse(&invoices[i]))
	}
	ctx.JSON(http.StatusOK, response)
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param invoiceId path int true "invoice id"
// @Success 200 {object} InvoiceDownloadResponse "link to the file that works for 5 minutes"
// @Failure 401,404,500 {object} handlers.ErrorResponse
// @Router /fundraisers/{id}/invoices/{invoiceId}/download-url [get]
func (h *Handler) GetInvoiceDownload(ctx *gin.Context) {
	fundraiserOfUser, _, ok := h.fundraiserOfCurrentUser(ctx)
	if !ok {
		return
	}
	invoiceID, err := strconv.ParseInt(ctx.Param("invoiceId"), 10, 64)
	if err != nil {
		invoiceNotFound(ctx)
		return
	}

	invoice, err := h.fundraisers.GetInvoice(ctx.Request.Context(), fundraiserOfUser.ID, invoiceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		invoiceNotFound(ctx)
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get invoice of fundraiser", err)
		return
	}

	downloadURL, err := h.logos.Store.PresignGet(ctx.Request.Context(), storage.InvoicesBucket, invoice.FileID, invoiceDownloadURLTTL)
	if err != nil {
		handlers.InternalError(ctx, "presign invoice download", err)
		return
	}

	ctx.JSON(http.StatusOK, InvoiceDownloadResponse{DownloadURL: downloadURL})
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body InvoiceUploadRequest true "invoice content type and size in bytes (max 10 MiB)"
// @Success 200 {object} InvoiceUploadResponse "PUT the file to uploadUrl, then add the invoice with uploadId"
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "fundraiser is closed or blocked"
// @Router /fundraisers/{id}/invoices/upload-url [post]
func (h *Handler) RequestInvoiceUpload(ctx *gin.Context) {
	openFundraiser, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	var request InvoiceUploadRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	uploadID := util.NewID()
	uploadURL, err := h.logos.Store.PresignPut(
		ctx.Request.Context(),
		storage.UploadsBucket,
		invoiceUploadKey(openFundraiser.ID, uploadID),
		request.ContentType,
		request.Size,
		avatar.UploadURLTTL,
	)
	if err != nil {
		handlers.InternalError(ctx, "presign invoice upload", err)
		return
	}

	ctx.JSON(http.StatusOK, InvoiceUploadResponse{UploadID: uploadID, UploadURL: uploadURL})
}

// @Tags fundraisers
// @Param id path int true "fundraiser id"
// @Param body body CreateInvoiceRequest true "uploaded file, what was bought (max 140 characters), amount in grosze and the date of the invoice as YYYY-MM-DD"
// @Success 201 {object} InvoiceResponse
// @Failure 400,401,403,404,500 {object} handlers.ErrorResponse
// @Failure 409 {object} handlers.ErrorResponse "file is not uploaded, or the fundraiser is closed or blocked"
// @Router /fundraisers/{id}/invoices [post]
func (h *Handler) CreateInvoice(ctx *gin.Context) {
	openFundraiser, ok := h.openFundraiserOfTreasurer(ctx)
	if !ok {
		return
	}

	var request CreateInvoiceRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	invoice, err := request.toInvoice()
	if err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	invoice.FundraiserID = openFundraiser.ID
	invoice.FileID = util.NewID()

	uploadKey := invoiceUploadKey(openFundraiser.ID, request.UploadID)
	err = h.logos.Store.Copy(ctx.Request.Context(), storage.UploadsBucket, uploadKey, storage.InvoicesBucket, invoice.FileID)
	if errors.Is(err, storage.ErrNotFound) {
		handlers.Error(ctx, http.StatusConflict, "file is not uploaded")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "copy invoice", err)
		return
	}

	created, err := h.fundraisers.CreateInvoice(ctx.Request.Context(), invoice)
	if err != nil {
		h.deleteFile(ctx.Request.Context(), storage.InvoicesBucket, invoice.FileID)
		createInvoiceFailed(ctx, err)
		return
	}
	h.deleteFile(ctx.Request.Context(), storage.UploadsBucket, uploadKey)

	ctx.JSON(http.StatusCreated, NewInvoiceResponse(created))
}

func createInvoiceFailed(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fundraiserNotFound(ctx)
	case errors.Is(err, fundraiser.ErrClosed), errors.Is(err, fundraiser.ErrBlocked):
		handlers.Error(ctx, http.StatusConflict, err.Error())
	default:
		handlers.InternalError(ctx, "create invoice of fundraiser", err)
	}
}

func invoiceNotFound(ctx *gin.Context) {
	handlers.Error(ctx, http.StatusNotFound, "invoice not found")
}

func (h *Handler) deleteFile(ctx context.Context, bucket, key string) {
	if err := h.logos.Store.Delete(ctx, bucket, key); err != nil {
		slog.WarnContext(ctx, "delete invoice file", "bucket", bucket, "key", key, "error", err)
	}
}

func invoiceUploadKey(fundraiserID int64, uploadID string) string {
	return "fundraiser-invoices/" + strconv.FormatInt(fundraiserID, 10) + "/" + uploadID
}
