package avatar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
)

type fakeUsers struct {
	userID   int64
	avatarID string
}

func (f *fakeUsers) SetAvatarID(_ context.Context, id int64, avatarID string) error {
	f.userID = id
	f.avatarID = avatarID
	return nil
}

type fakeStore struct {
	key         string
	contentType string
	ttl         time.Duration
}

func (f *fakeStore) PresignPut(_ context.Context, key, contentType string, ttl time.Duration) (string, error) {
	f.key = key
	f.contentType = contentType
	f.ttl = ttl
	return "https://storage.test/upload/" + key, nil
}

func (f *fakeStore) PublicURL(key string) string {
	return "https://storage.test/" + key
}

func requestUpload(t *testing.T, users *fakeUsers, store *fakeStore, body string, userID int64, withToken bool) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(users, store).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

	req := httptest.NewRequest(http.MethodPost, "/user/me/avatar/upload-url", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if withToken {
		token, err := jwt.Generate(userID, model.RoleUser)
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		req.AddCookie(&http.Cookie{Name: cookies.AccessToken, Value: token})
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestRequestUpload(t *testing.T) {
	tests := []struct {
		contentType string
		ext         string
	}{
		{"image/png", ".png"},
		{"image/jpeg", ".jpg"},
	}

	for _, tt := range tests {
		t.Run(tt.contentType, func(t *testing.T) {
			users, store := &fakeUsers{}, &fakeStore{}
			rec := requestUpload(t, users, store, `{"contentType":"`+tt.contentType+`"}`, 5, true)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
			}
			var got UploadResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if want := "https://storage.test/upload/" + store.key; got.UploadURL != want {
				t.Fatalf("uploadUrl = %q, want %q", got.UploadURL, want)
			}
			if !strings.HasSuffix(store.key, tt.ext) {
				t.Fatalf("key = %q, want suffix %q", store.key, tt.ext)
			}
			if users.userID != 5 || users.avatarID != store.key {
				t.Fatalf("saved avatar = (%d, %q), want (5, %q)", users.userID, users.avatarID, store.key)
			}
			if store.contentType != tt.contentType {
				t.Fatalf("presigned content type = %q, want %q", store.contentType, tt.contentType)
			}
			if store.ttl != 5*time.Minute {
				t.Fatalf("ttl = %v, want %v", store.ttl, 5*time.Minute)
			}
		})
	}
}

func TestRequestUploadBadRequest(t *testing.T) {
	tests := map[string]string{
		"unsupported type": `{"contentType":"image/gif"}`,
		"missing type":     `{}`,
		"invalid json":     `not json`,
	}

	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			users, store := &fakeUsers{}, &fakeStore{}
			rec := requestUpload(t, users, store, body, 5, true)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			var got handlers.ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode body %q: %v", rec.Body.String(), err)
			}
			if users.avatarID != "" || store.key != "" {
				t.Fatalf("nothing should be saved or presigned, got avatar %q, key %q", users.avatarID, store.key)
			}
		})
	}
}

func TestRequestUploadUnauthorized(t *testing.T) {
	users, store := &fakeUsers{}, &fakeStore{}
	rec := requestUpload(t, users, store, `{"contentType":"image/png"}`, 0, false)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}
	if users.avatarID != "" || store.key != "" {
		t.Fatalf("nothing should be saved or presigned, got avatar %q, key %q", users.avatarID, store.key)
	}
}
