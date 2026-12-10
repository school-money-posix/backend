package users

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
)

type fakeUsers map[int64]*model.User

func (f fakeUsers) GetByID(_ context.Context, id int64) (*model.User, error) {
	return f[id], nil
}

func TestMe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)
	admin := &model.User{ID: 7, FirstName: "Ada", LastName: "Admin", Email: "admin@example.com", Role: model.RoleAdmin}

	r := gin.New()
	NewHandler().RegisterRoutes(r.Group("/", middleware.Auth(jwt, fakeUsers{admin.ID: admin})))

	token, err := jwt.Generate(admin.ID)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.AddCookie(&http.Cookie{Name: cookies.AccessToken, Value: token})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got UserResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if want := NewUserResponse(admin); got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
}
