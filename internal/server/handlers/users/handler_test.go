package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/user"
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
	mePath              = "/user/me"
	uploadURLPath       = "/user/me/avatar/upload-url"
	uploadedPath        = "/user/me/avatar/uploaded"
	avatarPath          = "/user/me/avatar"
	passwordPath        = "/user/me/password"
	externalAccountPath = "/user/me/external-account"
	testStorageURL      = "https://storage.test/"
	stagedAvatarKey     = "uploads/avatars/7"
	currentPassword     = "old-password"
)

var (
	currentPasswordHash = mustHashPassword(currentPassword)
	admin               = model.User{ID: 7, FirstName: "Ada", LastName: "Admin", Email: "admin@example.com", PasswordHash: currentPasswordHash, Role: model.RoleAdmin}
)

func mustHashPassword(password string) string {
	hash, err := util.HashPassword(password)
	if err != nil {
		panic(err)
	}
	return hash
}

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

func (f fakeUsers) SetAvatarID(_ context.Context, id int64, avatarID *string) (*string, error) {
	u, ok := f[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	old := u.AvatarID
	u.AvatarID = avatarID
	return old, nil
}

func (f fakeUsers) UpdateProfile(_ context.Context, id int64, params user.UpdateProfileParams) (*model.User, error) {
	u, ok := f[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	for _, other := range f {
		if other.ID != id && other.Email == params.Email {
			return nil, gorm.ErrDuplicatedKey
		}
	}
	u.FirstName, u.LastName, u.Email = params.FirstName, params.LastName, params.Email
	c := *u
	return &c, nil
}

func (f fakeUsers) SetPasswordHash(_ context.Context, id int64, passwordHash string) error {
	u, ok := f[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	u.PasswordHash = passwordHash
	return nil
}

func (f fakeUsers) SetExternalIBAN(_ context.Context, id int64, iban string) (*model.User, error) {
	u, ok := f[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	u.ExternalIBAN = &iban
	c := *u
	return &c, nil
}

type fakeStore struct {
	objects     map[string]bool
	deleteErr   error
	presigned   string
	contentType string
	size        int64
	ttl         time.Duration
}

func (f *fakeStore) PresignPut(_ context.Context, bucket, key, contentType string, size int64, ttl time.Duration) (string, error) {
	f.presigned = bucket + "/" + key
	f.contentType = contentType
	f.size = size
	f.ttl = ttl
	return testStorageURL + "upload/" + f.presigned, nil
}

func (f *fakeStore) PresignGet(_ context.Context, bucket, key string, _ time.Duration) (string, error) {
	return testStorageURL + "download/" + bucket + "/" + key, nil
}

func (f *fakeStore) Copy(_ context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	if !f.objects[srcBucket+"/"+srcKey] {
		return storage.ErrNotFound
	}
	f.objects[dstBucket+"/"+dstKey] = true
	return nil
}

func (f *fakeStore) Delete(_ context.Context, bucket, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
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

func expectStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	expectStatus(t, rec, status)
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

func TestUpdateProfile(t *testing.T) {
	users, store := newUsers(nil), &fakeStore{}
	body := `{"firstName":" Anna ","lastName":"Kowalska ","email":"anna.k@example.com"}`
	got := decode[UserResponse](t, serve(t, users, store, http.MethodPut, mePath, body, admin.ID), http.StatusOK)

	want := UserResponse{ID: admin.ID, FirstName: "Anna", LastName: "Kowalska", Email: "anna.k@example.com", Role: model.RoleAdmin}
	if got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
	if got := decode[UserResponse](t, serve(t, users, store, http.MethodGet, mePath, "", admin.ID), http.StatusOK); got != want {
		t.Fatalf("me after update = %+v, want %+v", got, want)
	}
}

func TestUpdateProfileRejected(t *testing.T) {
	ben := model.User{ID: 8, FirstName: "Ben", LastName: "Nowak", Email: "ben@example.com", Role: model.RoleUser}
	valid := `{"firstName":"Anna","lastName":"Kowalska","email":"anna.k@example.com"}`

	tests := map[string]struct {
		body   string
		userID int64
		status int
		error  string
	}{
		"blank first name":  {`{"firstName":" ","lastName":"Kowalska","email":"anna.k@example.com"}`, admin.ID, http.StatusBadRequest, "firstName and lastName must not be blank"},
		"missing last name": {`{"firstName":"Anna","email":"anna.k@example.com"}`, admin.ID, http.StatusBadRequest, ""},
		"missing email":     {`{"firstName":"Anna","lastName":"Kowalska"}`, admin.ID, http.StatusBadRequest, ""},
		"invalid email":     {`{"firstName":"Anna","lastName":"Kowalska","email":"anna.k"}`, admin.ID, http.StatusBadRequest, ""},
		"invalid json":      {`not json`, admin.ID, http.StatusBadRequest, ""},
		"email taken":       {`{"firstName":"Anna","lastName":"Kowalska","email":"ben@example.com"}`, admin.ID, http.StatusConflict, "email already taken"},
		"deleted user":      {valid, 99, http.StatusNotFound, "user not found"},
		"unauthorized":      {valid, 0, http.StatusUnauthorized, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			users, other := newUsers(nil), ben
			users[ben.ID] = &other
			got := decode[handlers.ErrorResponse](t, serve(t, users, &fakeStore{}, http.MethodPut, mePath, tt.body, tt.userID), tt.status)

			if tt.error != "" && got.Error != tt.error {
				t.Fatalf("error = %q, want %q", got.Error, tt.error)
			}
			if got := *users[admin.ID]; got != admin {
				t.Fatalf("user changed to %+v", got)
			}
		})
	}
}

func TestChangePassword(t *testing.T) {
	users := newUsers(nil)
	expectStatus(t, serve(t, users, &fakeStore{}, http.MethodPut, passwordPath, passwordBody(currentPassword, "new-password"), admin.ID), http.StatusNoContent)

	assertPassword(t, users[admin.ID].PasswordHash, "new-password", true)
	assertPassword(t, users[admin.ID].PasswordHash, currentPassword, false)
}

func TestChangePasswordRejected(t *testing.T) {
	valid := passwordBody(currentPassword, "new-password")

	tests := map[string]struct {
		body   string
		userID int64
		status int
		error  string
	}{
		"wrong current password":          {passwordBody("wrong-password", "new-password"), admin.ID, http.StatusForbidden, "current password is incorrect"},
		"missing current password":        {`{"newPassword":"new-password"}`, admin.ID, http.StatusBadRequest, ""},
		"missing new password":            {`{"currentPassword":"old-password"}`, admin.ID, http.StatusBadRequest, ""},
		"new password too short":          {passwordBody(currentPassword, "1234567"), admin.ID, http.StatusBadRequest, ""},
		"new password over 72 characters": {passwordBody(currentPassword, strings.Repeat("a", 73)), admin.ID, http.StatusBadRequest, ""},
		"new password over 72 bytes":      {passwordBody(currentPassword, strings.Repeat("ą", 37)), admin.ID, http.StatusBadRequest, "password must be at most 72 bytes"},
		"invalid json":                    {`not json`, admin.ID, http.StatusBadRequest, ""},
		"deleted user":                    {valid, 99, http.StatusNotFound, "user not found"},
		"unauthorized":                    {valid, 0, http.StatusUnauthorized, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			users := newUsers(nil)
			got := decode[handlers.ErrorResponse](t, serve(t, users, &fakeStore{}, http.MethodPut, passwordPath, tt.body, tt.userID), tt.status)

			if tt.error != "" && got.Error != tt.error {
				t.Fatalf("error = %q, want %q", got.Error, tt.error)
			}
			if users[admin.ID].PasswordHash != currentPasswordHash {
				t.Fatal("password hash changed")
			}
		})
	}
}

func passwordBody(current, next string) string {
	b, err := json.Marshal(ChangePasswordRequest{CurrentPassword: current, NewPassword: next})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func assertPassword(t *testing.T, hash, password string, want bool) {
	t.Helper()
	got, err := util.PasswordMatches(hash, password)
	if err != nil {
		t.Fatalf("PasswordMatches: %v", err)
	}
	if got != want {
		t.Fatalf("password %q matches = %v, want %v", password, got, want)
	}
}

func TestSetExternalAccount(t *testing.T) {
	users, store := newUsers(nil), &fakeStore{}
	put := serve(t, users, store, http.MethodPut, externalAccountPath, `{"iban":"pl61 1090 1014 0000 0712 1981 2874"}`, admin.ID)
	me := serve(t, users, store, http.MethodGet, mePath, "", admin.ID)

	want := map[string]any{
		"id": 7.0, "firstName": "Ada", "lastName": "Admin", "email": "admin@example.com",
		"avatarUrl": nil, "externalIban": "PL61109010140000071219812874", "role": "admin",
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{"put": put, "me": me} {
		if got := decode[map[string]any](t, rec, http.StatusOK); !maps.Equal(got, want) {
			t.Fatalf("%s body = %v, want %v", name, got, want)
		}
	}
}

func TestSetExternalAccountRejected(t *testing.T) {
	valid := `{"iban":"PL61109010140000071219812874"}`

	tests := map[string]struct {
		body   string
		userID int64
		status int
		error  string
	}{
		"wrong checksum":      {`{"iban":"PL61109010140000071219812875"}`, admin.ID, http.StatusBadRequest, "iban must be a valid Polish IBAN"},
		"other country":       {`{"iban":"DE89370400440532013000"}`, admin.ID, http.StatusBadRequest, "iban must be a valid Polish IBAN"},
		"only spaces":         {`{"iban":"   "}`, admin.ID, http.StatusBadRequest, "iban must be a valid Polish IBAN"},
		"SchoolMoney account": {`{"iban":"` + util.NewIBAN() + `"}`, admin.ID, http.StatusBadRequest, "iban must not be a SchoolMoney account"},
		"missing iban":        {`{}`, admin.ID, http.StatusBadRequest, ""},
		"invalid json":        {`not json`, admin.ID, http.StatusBadRequest, ""},
		"deleted user":        {valid, 99, http.StatusNotFound, "user not found"},
		"unauthorized":        {valid, 0, http.StatusUnauthorized, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			users := newUsers(nil)
			got := decode[handlers.ErrorResponse](t, serve(t, users, &fakeStore{}, http.MethodPut, externalAccountPath, tt.body, tt.userID), tt.status)

			if tt.error != "" && got.Error != tt.error {
				t.Fatalf("error = %q, want %q", got.Error, tt.error)
			}
			if iban := users[admin.ID].ExternalIBAN; iban != nil {
				t.Fatalf("external iban = %q, want none", *iban)
			}
		})
	}
}

func TestRequestAvatarUpload(t *testing.T) {
	tests := map[string]struct {
		contentType string
		size        int64
	}{
		"png of 1 byte": {"image/png", 1},
		"jpeg of 1 MiB": {"image/jpeg", 1 << 20},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			users, store := newUsers(nil), &fakeStore{}
			body := fmt.Sprintf(`{"contentType":%q,"size":%d}`, tt.contentType, tt.size)
			got := decode[AvatarUploadResponse](t, serve(t, users, store, http.MethodPost, uploadURLPath, body, admin.ID), http.StatusOK)

			if want := testStorageURL + "upload/" + stagedAvatarKey; got.UploadURL != want {
				t.Fatalf("uploadUrl = %q, want %q", got.UploadURL, want)
			}
			if store.contentType != tt.contentType {
				t.Fatalf("presigned content type = %q, want %q", store.contentType, tt.contentType)
			}
			if store.size != tt.size {
				t.Fatalf("presigned size = %d, want %d", store.size, tt.size)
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
		"unsupported type": {`{"contentType":"image/gif","size":100}`, admin.ID, http.StatusBadRequest},
		"missing type":     {`{"size":100}`, admin.ID, http.StatusBadRequest},
		"missing size":     {`{"contentType":"image/png"}`, admin.ID, http.StatusBadRequest},
		"negative size":    {`{"contentType":"image/png","size":-1}`, admin.ID, http.StatusBadRequest},
		"over 1 MiB":       {`{"contentType":"image/png","size":1048577}`, admin.ID, http.StatusBadRequest},
		"invalid json":     {`not json`, admin.ID, http.StatusBadRequest},
		"unauthorized":     {`{"contentType":"image/png","size":100}`, 0, http.StatusUnauthorized},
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
	tests := map[string]struct {
		deleteErr error
		kept      []string
	}{
		"replaces avatar":      {nil, nil},
		"storage delete fails": {errors.New("storage down"), []string{stagedAvatarKey, "avatars/old"}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			oldID := "old"
			users := newUsers(&oldID)
			store := &fakeStore{objects: map[string]bool{stagedAvatarKey: true, "avatars/old": true}, deleteErr: tt.deleteErr}
			expectStatus(t, serve(t, users, store, http.MethodPost, uploadedPath, "", admin.ID), http.StatusNoContent)

			newID := users[admin.ID].AvatarID
			if newID == nil || *newID == oldID {
				t.Fatalf("avatar id was not replaced")
			}
			want := map[string]bool{"avatars/" + *newID: true}
			for _, key := range tt.kept {
				want[key] = true
			}
			if !maps.Equal(store.objects, want) {
				t.Fatalf("objects = %v, want %v", store.objects, want)
			}
		})
	}
}

func TestConfirmAvatarUploadRejected(t *testing.T) {
	tests := map[string]struct {
		userID int64
		status int
	}{
		"file is not uploaded": {admin.ID, http.StatusConflict},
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

func TestDeleteAvatar(t *testing.T) {
	oldID := "old"
	tests := map[string]struct {
		avatarID  *string
		deleteErr error
		want      map[string]bool
	}{
		"removes avatar":       {&oldID, nil, map[string]bool{"avatars/other": true}},
		"no avatar":            {nil, nil, map[string]bool{"avatars/old": true, "avatars/other": true}},
		"storage delete fails": {&oldID, errors.New("storage down"), map[string]bool{"avatars/old": true, "avatars/other": true}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			users := newUsers(tt.avatarID)
			store := &fakeStore{objects: map[string]bool{"avatars/old": true, "avatars/other": true}, deleteErr: tt.deleteErr}
			expectStatus(t, serve(t, users, store, http.MethodDelete, avatarPath, "", admin.ID), http.StatusNoContent)

			if got := users[admin.ID].AvatarID; got != nil {
				t.Fatalf("avatar id = %q, want nil", *got)
			}
			if !maps.Equal(store.objects, tt.want) {
				t.Fatalf("objects = %v, want %v", store.objects, tt.want)
			}
		})
	}
}

func TestDeleteAvatarUnauthorized(t *testing.T) {
	oldID := "old"
	users := newUsers(&oldID)
	store := &fakeStore{objects: map[string]bool{"avatars/old": true}}
	decode[handlers.ErrorResponse](t, serve(t, users, store, http.MethodDelete, avatarPath, "", 0), http.StatusUnauthorized)

	if got := users[admin.ID].AvatarID; got == nil || *got != oldID {
		t.Fatalf("avatar id = %v, want %q", got, oldID)
	}
	if want := map[string]bool{"avatars/old": true}; !maps.Equal(store.objects, want) {
		t.Fatalf("objects = %v, want %v", store.objects, want)
	}
}

func TestAvatarOfDeletedUser(t *testing.T) {
	tests := map[string]struct{ method, path string }{
		"confirm": {http.MethodPost, uploadedPath},
		"delete":  {http.MethodDelete, avatarPath},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{objects: map[string]bool{"uploads/avatars/99": true}}
			got := decode[handlers.ErrorResponse](t, serve(t, newUsers(nil), store, tt.method, tt.path, "", 99), http.StatusNotFound)

			if want := "user not found"; got.Error != want {
				t.Fatalf("error = %q, want %q", got.Error, want)
			}
			if want := map[string]bool{"uploads/avatars/99": true}; !maps.Equal(store.objects, want) {
				t.Fatalf("objects = %v, want %v", store.objects, want)
			}
		})
	}
}
