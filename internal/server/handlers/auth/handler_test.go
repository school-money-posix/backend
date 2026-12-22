package auth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/database/user"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	userEmail    = "anna@example.com"
	userPassword = "correct-password"
	refreshValue = "refresh-1"
)

type fakeUsers struct {
	user.UserRepository
	u *model.User
}

func (f fakeUsers) GetByEmail(_ context.Context, email string) (*model.User, error) {
	if f.u == nil || f.u.Email != email {
		return nil, gorm.ErrRecordNotFound
	}
	return f.u, nil
}

func (f fakeUsers) GetByID(_ context.Context, id int64) (*model.User, error) {
	if f.u == nil || f.u.ID != id {
		return nil, gorm.ErrRecordNotFound
	}
	return f.u, nil
}

type fakeBlocks struct {
	blocked bool
	err     error
}

func (f fakeBlocks) IsBlocked(context.Context, int64) (bool, error) { return f.blocked, f.err }

type fakeRefreshTokens struct{ userID int64 }

func (f fakeRefreshTokens) Create(context.Context, int64) (string, error) { return "refresh-2", nil }

func (f fakeRefreshTokens) Consume(_ context.Context, token string) (int64, error) {
	if token != refreshValue {
		return 0, redis.Nil
	}
	return f.userID, nil
}

func (f fakeRefreshTokens) Delete(context.Context, string) error { return nil }

func newRouter(t *testing.T, blocks fakeBlocks) *gin.Engine {
	t.Helper()
	hash, err := util.HashPassword(userPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	u := &model.User{ID: 5, FirstName: "Anna", LastName: "Kowalska", Email: userEmail, PasswordHash: hash, Role: model.RoleUser}
	cfg := config.AuthConfig{AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(fakeUsers{u: u}, blocks, nil, fakeRefreshTokens{userID: u.ID}, jwt, cfg).RegisterRoutes(r)
	return r
}

func post(t *testing.T, r *gin.Engine, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func setsSession(rec *httptest.ResponseRecorder) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookies.AccessToken && c.Value != "" {
			return true
		}
	}
	return false
}

func TestLoginOfBlockedUser(t *testing.T) {
	tests := []struct {
		name     string
		blocks   fakeBlocks
		password string
		wantCode int
	}{
		{name: "not blocked", password: userPassword, wantCode: http.StatusOK},
		{name: "blocked", blocks: fakeBlocks{blocked: true}, password: userPassword, wantCode: http.StatusForbidden},
		{name: "blocked with a wrong password does not reveal the block", blocks: fakeBlocks{blocked: true}, password: "wrong", wantCode: http.StatusUnauthorized},
		{name: "lookup fails", blocks: fakeBlocks{err: errors.New("db down")}, password: userPassword, wantCode: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(t, newRouter(t, tt.blocks), "/auth/login", `{"email":"`+userEmail+`","password":"`+tt.password+`"}`, nil)
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantCode, rec.Body.String())
			}
			if got, want := setsSession(rec), tt.wantCode == http.StatusOK; got != want {
				t.Fatalf("session cookie set = %v, want %v", got, want)
			}
		})
	}
}

func TestLoginBlockedMessage(t *testing.T) {
	rec := post(t, newRouter(t, fakeBlocks{blocked: true}), "/auth/login", `{"email":"`+userEmail+`","password":"`+userPassword+`"}`, nil)

	if want := `{"error":"` + handlers.AccountBlockedMessage + `"}`; rec.Body.String() != want {
		t.Fatalf("body = %q, want %q", rec.Body.String(), want)
	}
}

func TestRefreshOfBlockedUser(t *testing.T) {
	cookie := &http.Cookie{Name: cookies.RefreshToken, Value: refreshValue}

	if rec := post(t, newRouter(t, fakeBlocks{}), "/auth/refresh", "", cookie); rec.Code != http.StatusNoContent || !setsSession(rec) {
		t.Fatalf("not blocked: status = %d session = %v, want %d with a new session", rec.Code, setsSession(rec), http.StatusNoContent)
	}

	rec := post(t, newRouter(t, fakeBlocks{blocked: true}), "/auth/refresh", "", cookie)
	if rec.Code != http.StatusForbidden || setsSession(rec) {
		t.Fatalf("blocked: status = %d session = %v, want %d without a new session", rec.Code, setsSession(rec), http.StatusForbidden)
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookies.RefreshToken && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("blocked: refresh cookie was not cleared")
	}
}
