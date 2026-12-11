package users

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/handlers"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	mePath          = "/user/me"
	uploadURLPath   = "/user/me/avatar/upload-url"
	uploadedPath    = "/user/me/avatar/uploaded"
	testStorageURL  = "https://storage.test/"
	stagedAvatarKey = "uploads/avatars/7"
)

var admin = model.User{ID: 7, FirstName: "Ada", LastName: "Admin", Email: "admin@example.com", Role: model.RoleAdmin}

type fakeUsers map[int64]*model.User

func newUsers(avatarID *string) fakeUsers {
	u := admin
	u.AvatarID = avatarID
	return fakeUsers{u.ID: &u}
}

func (f fakeUsers) GetByID(_ context.Context, id int64) (*model.User, error) {
	u, ok := f[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c := *u
	return &c, nil
}

func (f fakeUsers) SetAvatarID(_ context.Context, id int64, avatarID string) error {
	f[id].AvatarID = &avatarID
	return nil
}

type fakeStore struct {
	objects     map[string]bool
	presigned   string
	contentType string
	ttl         time.Duration
}

func (f *fakeStore) PresignPut(_ context.Context, bucket, key, contentType string, ttl time.Duration) (string, error) {
	f.presigned = bucket + "/" + key
	f.contentType = contentType
	f.ttl = ttl
	return testStorageURL + "upload/" + f.presigned, nil
}

func (f *fakeStore) Copy(_ context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	if !f.objects[srcBucket+"/"+srcKey] {
		return storage.ErrNotFound
	}
	f.objects[dstBucket+"/"+dstKey] = true
	return nil
}

func (f *fakeStore) Delete(_ context.Context, bucket, key string) error {
	delete(f.objects, bucket+"/"+key)
	return nil
}

func (f *fakeStore) PublicURL(bucket, key string) string {
	return testStorageURL + bucket + "/" + key
}

func serve(t *testing.T, users fakeUsers, store *fakeStore, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(users, store).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if userID != 0 {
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

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestMe(t *testing.T) {
	users, store := newUsers(nil), &fakeStore{}
	got := decode[UserResponse](t, serve(t, users, store, http.MethodGet, mePath, "", admin.ID), http.StatusOK)

	if want := NewUserResponse(users[admin.ID], store); got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
}

func TestMeAvatarURL(t *testing.T) {
	avatarID := "abc"
	got := decode[UserResponse](t, serve(t, newUsers(&avatarID), &fakeStore{}, http.MethodGet, mePath, "", admin.ID), http.StatusOK)

	if got.AvatarURL == nil {
		t.Fatal("avatarUrl = nil")
	}
	if want := testStorageURL + "avatars/abc"; *got.AvatarURL != want {
		t.Fatalf("avatarUrl = %q, want %q", *got.AvatarURL, want)
	}
}

func TestMeDeletedUser(t *testing.T) {
	got := decode[handlers.ErrorResponse](t, serve(t, newUsers(nil), &fakeStore{}, http.MethodGet, mePath, "", 99), http.StatusNotFound)

	if want := "user not found"; got.Error != want {
		t.Fatalf("error = %q, want %q", got.Error, want)
	}
}

func TestRequestAvatarUpload(t *testing.T) {
	for _, contentType := range []string{"image/png", "image/jpeg"} {
		t.Run(contentType, func(t *testing.T) {
			users, store := newUsers(nil), &fakeStore{}
			rec := serve(t, users, store, http.MethodPost, uploadURLPath, `{"contentType":"`+contentType+`"}`, admin.ID)
			got := decode[AvatarUploadResponse](t, rec, http.StatusOK)

			if want := testStorageURL + "upload/" + stagedAvatarKey; got.UploadURL != want {
				t.Fatalf("uploadUrl = %q, want %q", got.UploadURL, want)
			}
			if store.contentType != contentType {
				t.Fatalf("presigned content type = %q, want %q", store.contentType, contentType)
			}
			if store.ttl != avatarUploadURLTTL {
				t.Fatalf("ttl = %v, want %v", store.ttl, avatarUploadURLTTL)
			}
			if users[admin.ID].AvatarID != nil {
				t.Fatalf("avatar id = %q, want it unchanged until the upload is confirmed", *users[admin.ID].AvatarID)
			}
		})
	}
}

func TestRequestAvatarUploadRejected(t *testing.T) {
	tests := map[string]struct {
		body   string
		userID int64
		status int
	}{
		"unsupported type": {`{"contentType":"image/gif"}`, admin.ID, http.StatusBadRequest},
		"missing type":     {`{}`, admin.ID, http.StatusBadRequest},
		"invalid json":     {`not json`, admin.ID, http.StatusBadRequest},
		"unauthorized":     {`{"contentType":"image/png"}`, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			decode[handlers.ErrorResponse](t, serve(t, newUsers(nil), store, http.MethodPost, uploadURLPath, tt.body, tt.userID), tt.status)

			if store.presigned != "" {
				t.Fatalf("presigned %q, want nothing presigned", store.presigned)
			}
		})
	}
}

func TestConfirmAvatarUpload(t *testing.T) {
	oldID := "old"
	users := newUsers(&oldID)
	store := &fakeStore{objects: map[string]bool{stagedAvatarKey: true, "avatars/old": true}}
	got := decode[UserResponse](t, serve(t, users, store, http.MethodPost, uploadedPath, "", admin.ID), http.StatusOK)

	newID := users[admin.ID].AvatarID
	if newID == nil || *newID == oldID {
		t.Fatalf("avatar id was not replaced")
	}
	if want := testStorageURL + "avatars/" + *newID; got.AvatarURL == nil || *got.AvatarURL != want {
		t.Fatalf("avatarUrl = %v, want %q", got.AvatarURL, want)
	}
	if want := map[string]bool{"avatars/" + *newID: true}; !maps.Equal(store.objects, want) {
		t.Fatalf("objects = %v, want %v", store.objects, want)
	}
}

func TestConfirmAvatarUploadRejected(t *testing.T) {
	tests := map[string]struct {
		userID int64
		status int
	}{
		"file is not uploaded": {admin.ID, http.StatusConflict},
		"deleted user":         {99, http.StatusNotFound},
		"unauthorized":         {0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			oldID := "old"
			users := newUsers(&oldID)
			store := &fakeStore{objects: map[string]bool{"avatars/old": true}}
			decode[handlers.ErrorResponse](t, serve(t, users, store, http.MethodPost, uploadedPath, "", tt.userID), tt.status)

			if got := *users[admin.ID].AvatarID; got != oldID {
				t.Fatalf("avatar id = %q, want %q", got, oldID)
			}
			if want := map[string]bool{"avatars/old": true}; !maps.Equal(store.objects, want) {
				t.Fatalf("objects = %v, want %v", store.objects, want)
			}
		})
	}
}
