package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	accessTokenCookie  = "access_token"
	refreshTokenCookie = "refresh_token"
)

func (h *Handler) setAuthCookies(ctx *gin.Context, accessToken, refreshToken string) {
	h.setCookie(ctx, accessTokenCookie, accessToken, "/", int(h.cfg.AccessTokenTTL.Seconds()))
	h.setCookie(ctx, refreshTokenCookie, refreshToken, basePath, int(h.cfg.RefreshTokenTTL.Seconds()))
}

func (h *Handler) clearAuthCookies(ctx *gin.Context) {
	h.setCookie(ctx, accessTokenCookie, "", "/", -1)
	h.setCookie(ctx, refreshTokenCookie, "", basePath, -1)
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
