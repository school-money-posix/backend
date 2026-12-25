package reports

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/reportpdf"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type reportStore interface {
	Class(ctx context.Context, id, userID int64, now time.Time) (*report.ClassReport, error)
}

type Handler struct {
	reports reportStore
	now     func() time.Time
	render  func(reportpdf.Document) ([]byte, error)
}

func NewHandler(reports reportStore, now func() time.Time) *Handler {
	return &Handler{reports: reports, now: now, render: reportpdf.Render}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	r.GET("/classes/:id/report", h.Class)
}

// @Tags reports
// @Summary Download the class report for the current school year
// @Produce application/pdf,application/json
// @Param id path int true "class id"
// @Success 200 {file} file "Class report PDF"
// @Header 200 {string} Content-Disposition "attachment with the class name and generation date"
// @Failure 401 {object} handlers.ErrorResponse "missing or invalid session"
// @Failure 403 {object} handlers.ErrorResponse "account is blocked"
// @Failure 404 {object} handlers.ErrorResponse "class not found or inaccessible"
// @Failure 500 {object} handlers.ErrorResponse "report data or PDF generation failed"
// @Router /classes/{id}/report [get]
func (h *Handler) Class(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, "class not found")
		return
	}
	data, err := h.reports.Class(ctx.Request.Context(), id, userID, h.now())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, "class not found")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "load class report", err)
		return
	}
	pdf, err := h.render(classDocument(data))
	if err != nil {
		handlers.InternalError(ctx, "generate class report", err)
		return
	}
	filename := "class-report-" + filenamePart(data.Name) + "-" + data.GeneratedAt.Format(time.DateOnly) + ".pdf"
	ctx.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	ctx.Header("Cache-Control", "no-store")
	ctx.Data(http.StatusOK, "application/pdf", pdf)
}

func filenamePart(s string) string {
	var name strings.Builder
	for i, ch := range []rune(s) {
		if i == 50 {
			break
		}
		if unicode.IsSpace(ch) || unicode.IsControl(ch) || strings.ContainsRune(`<>:"/\|?*`, ch) {
			ch = '-'
		}
		name.WriteRune(ch)
	}
	return name.String()
}
