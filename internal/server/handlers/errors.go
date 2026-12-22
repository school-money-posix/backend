package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// AccountBlockedMessage is the error shown to a user whose account an admin has blocked.
const AccountBlockedMessage = "account is blocked"

type ErrorResponse struct {
	Error string `json:"error"`
}

func Error(ctx *gin.Context, status int, msg string) {
	ctx.JSON(status, ErrorResponse{Error: msg})
}

func InternalError(ctx *gin.Context, msg string, err error) {
	slog.ErrorContext(ctx.Request.Context(), msg, "error", err)
	Error(ctx, http.StatusInternalServerError, "internal server error")
}
