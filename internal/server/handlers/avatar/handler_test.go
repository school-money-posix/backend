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

const (
	uploadURLPath   = "/user/me/avatar/upload-url"
	uploadedPath    = "/user/me/avatar/uploaded"
	testUserID      = 5
	testStoragePath = "https://storage.test/"
)

type fakeUsers struct {
	userID   int64
	avatarID string
}

func (f *fakeUsers) GetByID(_ context.Context, id int64) (*model.User, error) {
	u := &model.User{ID: id}
	if f.avatarID != "" {
		u.AvatarID = &f.avatarID
	}
	return u, nil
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
	existing    map[string]bool
}

func (f *fakeStore) PresignPut(_ context.Context, key, contentType string, ttl time.Duration) (string, error) {
	f.key = key
	f.contentType = contentType
	f.ttl = ttl
	return testStoragePath + "upload/" + key, nil
}

func (f *fakeStore) Exists(_ context.Context, key string) (bool, error) {
	return f.existing[key], nil
}

func (f *fakeStore) PublicURL(key string) string {
	return testStoragePath + key
}

func post(t *testing.T, users *fakeUsers, store *fakeStore, path, body string, withToken bool) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(users, store).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if withToken {
		token, err := jwt.Generate(testUserID, model.RoleUser)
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
			rec := post(t, users, store, uploadURLPath, `{"contentType":"`+tt.contentType+`"}`, true)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
			}
			var got UploadResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if want := testStoragePath + "upload/" + store.key; got.UploadURL != want {
				t.Fatalf("uploadUrl = %q, want %q", got.UploadURL, want)
			}
			if !strings.HasSuffix(store.key, tt.ext) {
				t.Fatalf("key = %q, want suffix %q", store.key, tt.ext)
			}
			if users.userID != testUserID || users.avatarID != store.key {
				t.Fatalf("saved avatar = (%d, %q), want (%d, %q)", users.userID, users.avatarID, testUserID, store.key)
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
			rec := post(t, users, store, uploadURLPath, body, true)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if users.avatarID != "" || store.key != "" {
				t.Fatalf("nothing should be saved or presigned, got avatar %q, key %q", users.avatarID, store.key)
			}
		})
	}
}

func TestRequestUploadUnauthorized(t *testing.T) {
	users, store := &fakeUsers{}, &fakeStore{}
	rec := post(t, users, store, uploadURLPath, `{"contentType":"image/png"}`, false)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}
	if users.avatarID != "" || store.key != "" {
		t.Fatalf("nothing should be saved or presigned, got avatar %q, key %q", users.avatarID, store.key)
	}
}

func TestNotifyUploaded(t *testing.T) {
	users := &fakeUsers{avatarID: "abc.png"}
	store := &fakeStore{existing: map[string]bool{"abc.png": true}}
	rec := post(t, users, store, uploadedPath, "", true)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got UploadedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if want := testStoragePath + "abc.png"; got.AvatarURL != want {
		t.Fatalf("avatarUrl = %q, want %q", got.AvatarURL, want)
	}
}

func TestNotifyUploadedErrors(t *testing.T) {
	tests := map[string]struct {
		users     *fakeUsers
		store     *fakeStore
		withToken bool
		status    int
	}{
		"upload was not requested": {&fakeUsers{}, &fakeStore{}, true, http.StatusBadRequest},
		"file is not in storage":   {&fakeUsers{avatarID: "abc.png"}, &fakeStore{}, true, http.StatusConflict},
		"unauthorized":             {&fakeUsers{avatarID: "abc.png"}, &fakeStore{existing: map[string]bool{"abc.png": true}}, false, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := post(t, tt.users, tt.store, uploadedPath, "", tt.withToken)

			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.status, rec.Body.String())
			}
			var got handlers.ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode body %q: %v", rec.Body.String(), err)
			}
		})
	}
}
