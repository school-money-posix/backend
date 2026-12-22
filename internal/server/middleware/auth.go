package middleware

import (
	"context"
	"net/http"
	"slices"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
)

const (
	userIDKey   = "userID"
	userRoleKey = "userRole"
)

func Auth(accessTokens *util.JWTManager) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		token, err := ctx.Cookie(cookies.AccessToken)
		if err != nil || token == "" {
			abort(ctx, http.StatusUnauthorized, "missing access token")
			return
		}

		userID, role, err := accessTokens.Parse(token)
		if err != nil {
			abort(ctx, http.StatusUnauthorized, "invalid access token")
			return
		}

		ctx.Set(userIDKey, userID)
		ctx.Set(userRoleKey, role)
		ctx.Next()
	}
}

type blockChecker interface {
	IsBlocked(ctx context.Context, userID int64) (bool, error)
}

// NotBlocked rejects requests of users an admin has blocked, so a block works at once
// and not only when the access token expires. It must run after Auth.
func NotBlocked(blocks blockChecker) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		userID, ok := UserID(ctx)
		if !ok {
			abort(ctx, http.StatusUnauthorized, "unauthorized")
			return
		}
		blocked, err := blocks.IsBlocked(ctx.Request.Context(), userID)
		if err != nil {
			handlers.InternalError(ctx, "check if user is blocked", err)
			ctx.Abort()
			return
		}
		if blocked {
			abort(ctx, http.StatusForbidden, handlers.AccountBlockedMessage)
			return
		}
		ctx.Next()
	}
}

func RequireRole(roles ...model.Role) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		role, ok := contextValue[model.Role](ctx, userRoleKey)
		if !ok {
			abort(ctx, http.StatusUnauthorized, "unauthorized")
			return
		}
		if !slices.Contains(roles, role) {
			abort(ctx, http.StatusForbidden, "forbidden")
			return
		}
		ctx.Next()
	}
}

func UserID(ctx *gin.Context) (int64, bool) {
	return contextValue[int64](ctx, userIDKey)
}

func contextValue[T any](ctx *gin.Context, key string) (T, bool) {
	v, ok := ctx.Get(key)
	if !ok {
		var zero T
		return zero, false
	}
	t, ok := v.(T)
	return t, ok
}

func abort(ctx *gin.Context, status int, msg string) {
	handlers.Error(ctx, status, msg)
	ctx.Abort()
}
