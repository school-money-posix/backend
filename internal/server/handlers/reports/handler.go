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
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/reportpdf"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type reportStore interface {
	Class(ctx context.Context, id, userID int64, now time.Time) (*report.ClassReport, error)
	Fundraiser(ctx context.Context, id, userID int64, now time.Time) (*report.FundraiserReport, error)
	Child(ctx context.Context, id, userID int64, now time.Time) (*report.ChildReport, error)
	System(ctx context.Context, now time.Time) (*report.SystemReport, error)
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
	r.GET("/fundraisers/:id/report", h.Fundraiser)
	r.GET("/children/:id/report", h.Child)
	r.GET("/admin/report", middleware.RequireRole(model.RoleAdmin), h.System)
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
	id, userID, ok := reportIDs(ctx, "class")
	if !ok {
		return
	}
	data, err := h.reports.Class(ctx.Request.Context(), id, userID, h.now())
	if reportFailed(ctx, "class", err) {
		return
	}
	h.send(ctx, "class", data.Name, data.GeneratedAt, classDocument(data))
}

// @Tags reports
// @Summary Download the lifetime report of a fundraiser
// @Produce application/pdf,application/json
// @Param id path int true "fundraiser id"
// @Success 200 {file} file "Fundraiser report PDF"
// @Header 200 {string} Content-Disposition "attachment with the fundraiser goal and generation date"
// @Failure 401 {object} handlers.ErrorResponse "missing or invalid session"
// @Failure 403 {object} handlers.ErrorResponse "account is blocked"
// @Failure 404 {object} handlers.ErrorResponse "fundraiser not found or inaccessible"
// @Failure 500 {object} handlers.ErrorResponse "report data or PDF generation failed"
// @Router /fundraisers/{id}/report [get]
func (h *Handler) Fundraiser(ctx *gin.Context) {
	id, userID, ok := reportIDs(ctx, "fundraiser")
	if !ok {
		return
	}
	data, err := h.reports.Fundraiser(ctx.Request.Context(), id, userID, h.now())
	if reportFailed(ctx, "fundraiser", err) {
		return
	}
	h.send(ctx, "fundraiser", data.Goal, data.GeneratedAt, fundraiserDocument(data))
}

// @Tags reports
// @Summary Download a child's report for the current school year
// @Description Linked parents see qualifying history. A treasurer who is not a linked parent sees only the class where the child is currently approved.
// @Produce application/pdf,application/json
// @Param id path int true "child id"
// @Success 200 {file} file "Child report PDF"
// @Header 200 {string} Content-Disposition "attachment with the child name and generation date"
// @Failure 401 {object} handlers.ErrorResponse "missing or invalid session"
// @Failure 403 {object} handlers.ErrorResponse "account is blocked"
// @Failure 404 {object} handlers.ErrorResponse "child not found or inaccessible"
// @Failure 500 {object} handlers.ErrorResponse "report data or PDF generation failed"
// @Router /children/{id}/report [get]
func (h *Handler) Child(ctx *gin.Context) {
	id, userID, ok := reportIDs(ctx, "child")
	if !ok {
		return
	}
	data, err := h.reports.Child(ctx.Request.Context(), id, userID, h.now())
	if reportFailed(ctx, "child", err) {
		return
	}
	h.send(ctx, "child", data.Name, data.GeneratedAt, childDocument(data))
}

// @Tags reports
// @Summary Download the report of all classes for the current school year
// @Produce application/pdf,application/json
// @Success 200 {file} file "System report PDF"
// @Header 200 {string} Content-Disposition "attachment with the generation date"
// @Failure 401 {object} handlers.ErrorResponse "missing or invalid session"
// @Failure 403 {object} handlers.ErrorResponse "user is not an admin, or the account is blocked"
// @Failure 500 {object} handlers.ErrorResponse "report data or PDF generation failed"
// @Router /admin/report [get]
func (h *Handler) System(ctx *gin.Context) {
	data, err := h.reports.System(ctx.Request.Context(), h.now())
	if err != nil {
		handlers.InternalError(ctx, "load system report", err)
		return
	}
	h.send(ctx, "system", "", data.GeneratedAt, systemDocument(data))
}

func reportIDs(ctx *gin.Context, kind string) (int64, int64, bool) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		handlers.Error(ctx, http.StatusUnauthorized, "unauthorized")
		return 0, 0, false
	}
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		handlers.Error(ctx, http.StatusNotFound, kind+" not found")
		return 0, 0, false
	}
	return id, userID, true
}

func reportFailed(ctx *gin.Context, kind string, err error) bool {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusNotFound, kind+" not found")
	} else if err != nil {
		handlers.InternalError(ctx, "load "+kind+" report", err)
	}
	return err != nil
}

func (h *Handler) send(ctx *gin.Context, kind, name string, generated time.Time, doc reportpdf.Document) {
	pdf, err := h.render(doc)
	if err != nil {
		handlers.InternalError(ctx, "generate "+kind+" report", err)
		return
	}
	filename := kind + "-report-"
	if name != "" {
		filename += filenamePart(name) + "-"
	}
	filename += generated.Format(time.DateOnly) + ".pdf"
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
