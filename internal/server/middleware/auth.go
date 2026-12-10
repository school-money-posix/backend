package middleware

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const currentUserKey = "currentUser"

type userGetter interface {
	GetByID(ctx context.Context, id int64) (*model.User, error)
}

func Auth(accessTokens *util.JWTManager, users userGetter) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		token, err := ctx.Cookie(cookies.AccessToken)
		if err != nil || token == "" {
			abort(ctx, http.StatusUnauthorized, "missing access token")
			return
		}

		userID, err := accessTokens.Parse(token)
		if err != nil {
			abort(ctx, http.StatusUnauthorized, "invalid access token")
			return
		}

		u, err := users.GetByID(ctx.Request.Context(), userID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			abort(ctx, http.StatusUnauthorized, "invalid access token")
			return
		}
		if err != nil {
			handlers.InternalError(ctx, "get current user", err)
			ctx.Abort()
			return
		}

		ctx.Set(currentUserKey, u)
		ctx.Next()
	}
}

func RequireRole(roles ...model.Role) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		u := CurrentUser(ctx)
		if u == nil {
			abort(ctx, http.StatusUnauthorized, "unauthorized")
			return
		}
		if !slices.Contains(roles, u.Role) {
			abort(ctx, http.StatusForbidden, "forbidden")
			return
		}
		ctx.Next()
	}
}

func CurrentUser(ctx *gin.Context) *model.User {
	v, ok := ctx.Get(currentUserKey)
	if !ok {
		return nil
	}
	u, _ := v.(*model.User)
	return u
}

func abort(ctx *gin.Context, status int, msg string) {
	handlers.Error(ctx, status, msg)
	ctx.Abort()
}
