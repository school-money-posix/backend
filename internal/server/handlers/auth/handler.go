package auth

import (
	"errors"
	"fmt"
	"net/http"

	"school-money-posix/backend/internal/cache/token"
	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/handlers/users"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const basePath = "/auth"

type Handler struct {
	users         user.UserRepository
	store         storage.Storage
	refreshTokens token.RefreshTokenRepository
	accessTokens  *util.JWTManager
	cfg           config.AuthConfig
}

func NewHandler(users user.UserRepository, store storage.Storage, refreshTokens token.RefreshTokenRepository, accessTokens *util.JWTManager, cfg config.AuthConfig) *Handler {
	return &Handler{
		users:         users,
		store:         store,
		refreshTokens: refreshTokens,
		accessTokens:  accessTokens,
		cfg:           cfg,
	}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	g := r.Group(basePath)
	g.POST("/signup", h.Signup)
	g.POST("/login", h.Login)
	g.POST("/refresh", h.Refresh)
	g.POST("/logout", h.Logout)
}

// @Tags auth
// @Param body body SignupRequest true "signup payload"
// @Success 201 {object} users.UserResponse
// @Failure 400,409,500 {object} handlers.ErrorResponse
// @Router /auth/signup [post]
func (h *Handler) Signup(ctx *gin.Context) {
	var req SignupRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		handlers.Error(ctx, http.StatusBadRequest, "password must be at most 72 bytes")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "hash password", err)
		return
	}

	u, err := h.users.Create(ctx.Request.Context(), user.CreateUserParams{
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		Email:        req.Email,
		PasswordHash: string(passwordHash),
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		handlers.Error(ctx, http.StatusConflict, "email already taken")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "create user", err)
		return
	}

	if err := h.startSession(ctx, u); err != nil {
		handlers.InternalError(ctx, "start session", err)
		return
	}

	ctx.JSON(http.StatusCreated, users.NewUserResponse(u, h.store))
}

// @Tags auth
// @Param body body LoginRequest true "login payload"
// @Success 200 {object} users.UserResponse
// @Failure 400,401,500 {object} handlers.ErrorResponse
// @Router /auth/login [post]
func (h *Handler) Login(ctx *gin.Context) {
	var req LoginRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		handlers.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	u, err := h.users.GetByEmail(ctx.Request.Context(), req.Email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		handlers.Error(ctx, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user by email", err)
		return
	}

	err = bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		handlers.Error(ctx, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "compare password", err)
		return
	}

	if err := h.startSession(ctx, u); err != nil {
		handlers.InternalError(ctx, "start session", err)
		return
	}

	ctx.JSON(http.StatusOK, users.NewUserResponse(u, h.store))
}

// @Tags auth
// @Success 204
// @Failure 401,500 {object} handlers.ErrorResponse
// @Router /auth/refresh [post]
func (h *Handler) Refresh(ctx *gin.Context) {
	refreshToken, err := ctx.Cookie(cookies.RefreshToken)
	if err != nil {
		handlers.Error(ctx, http.StatusUnauthorized, "missing refresh token")
		return
	}

	userID, err := h.refreshTokens.Consume(ctx.Request.Context(), refreshToken)
	if errors.Is(err, redis.Nil) {
		h.clearAuthCookies(ctx)
		handlers.Error(ctx, http.StatusUnauthorized, "invalid refresh token")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "consume refresh token", err)
		return
	}

	u, err := h.users.GetByID(ctx.Request.Context(), userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		h.clearAuthCookies(ctx)
		handlers.Error(ctx, http.StatusUnauthorized, "invalid refresh token")
		return
	}
	if err != nil {
		handlers.InternalError(ctx, "get user", err)
		return
	}

	if err := h.startSession(ctx, u); err != nil {
		handlers.InternalError(ctx, "start session", err)
		return
	}

	ctx.Status(http.StatusNoContent)
}

// @Tags auth
// @Success 204
// @Failure 500 {object} handlers.ErrorResponse
// @Router /auth/logout [post]
func (h *Handler) Logout(ctx *gin.Context) {
	if refreshToken, err := ctx.Cookie(cookies.RefreshToken); err == nil {
		if err := h.refreshTokens.Delete(ctx.Request.Context(), refreshToken); err != nil {
			handlers.InternalError(ctx, "delete refresh token", err)
			return
		}
	}

	h.clearAuthCookies(ctx)
	ctx.Status(http.StatusNoContent)
}

func (h *Handler) startSession(ctx *gin.Context, u *model.User) error {
	accessToken, err := h.accessTokens.Generate(u.ID, u.Role)
	if err != nil {
		return fmt.Errorf("generate access token: %w", err)
	}

	refreshToken, err := h.refreshTokens.Create(ctx.Request.Context(), u.ID)
	if err != nil {
		return fmt.Errorf("create refresh token: %w", err)
	}

	h.setAuthCookies(ctx, accessToken, refreshToken)
	return nil
}
