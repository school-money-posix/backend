package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

func InternalError(ctx *gin.Context, msg string, err error) {
	slog.ErrorContext(ctx.Request.Context(), msg, "error", err)
	ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
}
