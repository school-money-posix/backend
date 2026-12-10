package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var secret = []byte("test-secret-of-at-least-32-bytes-long")

type fakeUsers struct {
	users map[int64]*model.User
	err   error
}

func (f fakeUsers) GetByID(_ context.Context, id int64) (*model.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	u, ok := f.users[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return u, nil
}

var (
	regularUser = &model.User{ID: 1, Email: "user@example.com", Role: model.RoleUser}
	adminUser   = &model.User{ID: 2, Email: "admin@example.com", Role: model.RoleAdmin}
	allUsers    = fakeUsers{users: map[int64]*model.User{1: regularUser, 2: adminUser}}
)

func newRouter(users userGetter, extra ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	chain := append([]gin.HandlerFunc{Auth(util.NewJWTManager(secret, time.Minute), users)}, extra...)
	chain = append(chain, func(ctx *gin.Context) {
		ctx.String(http.StatusOK, CurrentUser(ctx).Email)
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

func token(t *testing.T, secret []byte, ttl time.Duration, userID int64) string {
	t.Helper()
	tok, err := util.NewJWTManager(secret, ttl).Generate(userID)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	return tok
}

func TestAuth(t *testing.T) {
	tests := []struct {
		name     string
		users    userGetter
		token    string
		wantCode int
		wantBody string
	}{
		{name: "missing cookie", users: allUsers, token: "", wantCode: http.StatusUnauthorized},
		{name: "garbage token", users: allUsers, token: "not-a-jwt", wantCode: http.StatusUnauthorized},
		{name: "expired token", users: allUsers, token: token(t, secret, -time.Minute, 1), wantCode: http.StatusUnauthorized},
		{name: "wrong secret", users: allUsers, token: token(t, []byte("another-secret-of-at-least-32-bytes"), time.Minute, 1), wantCode: http.StatusUnauthorized},
		{name: "deleted user", users: allUsers, token: token(t, secret, time.Minute, 99), wantCode: http.StatusUnauthorized},
		{name: "repository error", users: fakeUsers{err: errors.New("db down")}, token: token(t, secret, time.Minute, 1), wantCode: http.StatusInternalServerError},
		{name: "valid token", users: allUsers, token: token(t, secret, time.Minute, 1), wantCode: http.StatusOK, wantBody: regularUser.Email},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, newRouter(tt.users), tt.token)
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
	r := newRouter(allUsers, RequireRole(model.RoleAdmin))

	if rec := do(t, r, token(t, secret, time.Minute, regularUser.ID)); rec.Code != http.StatusForbidden {
		t.Fatalf("regular user: status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if rec := do(t, r, token(t, secret, time.Minute, adminUser.ID)); rec.Code != http.StatusOK {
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
