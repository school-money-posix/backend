package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

var secret = []byte("test-secret-of-at-least-32-bytes-long")

func newRouter(extra ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	chain := append([]gin.HandlerFunc{Auth(util.NewJWTManager(secret, time.Minute))}, extra...)
	chain = append(chain, func(ctx *gin.Context) {
		userID, ok := UserID(ctx)
		if !ok {
			ctx.Status(http.StatusInternalServerError)
			return
		}
		ctx.String(http.StatusOK, strconv.FormatInt(userID, 10))
	})
	r.GET("/protected", chain...)
	return r
}

func do(t *testing.T, r *gin.Engine, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: cookies.AccessToken, Value: token})
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func token(t *testing.T, secret []byte, ttl time.Duration, userID int64, role model.Role) string {
	t.Helper()
	tok, err := util.NewJWTManager(secret, ttl).Generate(userID, role)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	return tok
}

func tokenWithoutRole(t *testing.T, userID int64) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(userID, 10),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	}).SignedString(secret)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return tok
}

func TestAuth(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		wantCode int
		wantBody string
	}{
		{name: "missing cookie", token: "", wantCode: http.StatusUnauthorized},
		{name: "garbage token", token: "not-a-jwt", wantCode: http.StatusUnauthorized},
		{name: "expired token", token: token(t, secret, -time.Minute, 1, model.RoleUser), wantCode: http.StatusUnauthorized},
		{name: "wrong secret", token: token(t, []byte("another-secret-of-at-least-32-bytes"), time.Minute, 1, model.RoleUser), wantCode: http.StatusUnauthorized},
		{name: "missing role claim", token: tokenWithoutRole(t, 1), wantCode: http.StatusUnauthorized},
		{name: "valid token", token: token(t, secret, time.Minute, 42, model.RoleUser), wantCode: http.StatusOK, wantBody: "42"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, newRouter(), tt.token)
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantCode, rec.Body.String())
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Fatalf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestRequireRole(t *testing.T) {
	r := newRouter(RequireRole(model.RoleAdmin))

	if rec := do(t, r, token(t, secret, time.Minute, 1, model.RoleUser)); rec.Code != http.StatusForbidden {
		t.Fatalf("regular user: status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if rec := do(t, r, token(t, secret, time.Minute, 2, model.RoleAdmin)); rec.Code != http.StatusOK {
		t.Fatalf("admin: status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestRequireRoleWithoutAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/protected", RequireRole(model.RoleAdmin), func(ctx *gin.Context) { ctx.Status(http.StatusOK) })

	if rec := do(t, r, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestRequireRoleWrongType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/protected",
		func(ctx *gin.Context) { ctx.Set(userRoleKey, "admin") },
		RequireRole(model.RoleAdmin),
		func(ctx *gin.Context) { ctx.Status(http.StatusOK) },
	)

	if rec := do(t, r, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	if _, ok := UserID(ctx); ok {
		t.Fatal("missing key: ok = true, want false")
	}

	ctx.Set(userIDKey, "42")
	if _, ok := UserID(ctx); ok {
		t.Fatal("wrong type: ok = true, want false")
	}

	ctx.Set(userIDKey, int64(42))
	if id, ok := UserID(ctx); !ok || id != 42 {
		t.Fatalf("UserID = (%d, %t), want (42, true)", id, ok)
	}
}

type fakeBlocks struct {
	blocked map[int64]bool
	err     error
}

func (f fakeBlocks) IsBlocked(_ context.Context, userID int64) (bool, error) {
	return f.blocked[userID], f.err
}

func TestNotBlocked(t *testing.T) {
	tests := []struct {
		name     string
		blocks   fakeBlocks
		wantCode int
	}{
		{name: "user is not blocked", blocks: fakeBlocks{}, wantCode: http.StatusOK},
		{name: "user is blocked", blocks: fakeBlocks{blocked: map[int64]bool{7: true}}, wantCode: http.StatusForbidden},
		{name: "other user is blocked", blocks: fakeBlocks{blocked: map[int64]bool{8: true}}, wantCode: http.StatusOK},
		{name: "lookup fails", blocks: fakeBlocks{err: errors.New("db down")}, wantCode: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, newRouter(NotBlocked(tt.blocks)), token(t, secret, time.Minute, 7, model.RoleUser))
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantCode, rec.Body.String())
			}
		})
	}
}

func TestNotBlockedWithoutAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/protected", NotBlocked(fakeBlocks{}), func(ctx *gin.Context) { ctx.Status(http.StatusOK) })

	if rec := do(t, r, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}
