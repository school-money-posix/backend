package auth

import (
	"net/http"

	"school-money-posix/backend/internal/server/cookies"

	"github.com/gin-gonic/gin"
)

func (h *Handler) setAuthCookies(ctx *gin.Context, accessToken, refreshToken string) {
	h.setCookie(ctx, cookies.AccessToken, accessToken, "/", int(h.cfg.AccessTokenTTL.Seconds()))
	h.setCookie(ctx, cookies.RefreshToken, refreshToken, basePath, int(h.cfg.RefreshTokenTTL.Seconds()))
}

func (h *Handler) clearAuthCookies(ctx *gin.Context) {
	h.setCookie(ctx, cookies.AccessToken, "", "/", -1)
	h.setCookie(ctx, cookies.RefreshToken, "", basePath, -1)
}

func (h *Handler) setCookie(ctx *gin.Context, name, value, path string, maxAge int) {
	http.SetCookie(ctx.Writer, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}
