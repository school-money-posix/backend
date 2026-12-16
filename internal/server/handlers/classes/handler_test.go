package classes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
)

const (
	classesPath    = "/classes"
	testStorageURL = "https://storage.test/"
)

var (
	annaAvatar  = "anna-avatar"
	anna        = model.User{ID: 1, FirstName: "Anna", LastName: "Kowalska", Email: "anna@example.com", AvatarID: &annaAvatar}
	piotr       = model.User{ID: 2, FirstName: "Piotr", LastName: "Nowak", Email: "piotr@example.com"}
	generatedAt = time.Date(2026, 9, 3, 10, 15, 0, 0, time.UTC)
)

type fakeClasses struct {
	err     error
	users   map[int64]model.User
	classes map[int64]*model.Class
	nextID  int64
}

func newClasses() *fakeClasses {
	return &fakeClasses{
		users:   map[int64]model.User{anna.ID: anna, piotr.ID: piotr},
		classes: map[int64]*model.Class{},
	}
}

func (f *fakeClasses) Create(_ context.Context, treasurerID int64, c model.Class) (*model.Class, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.nextID++
	c.ID = f.nextID
	c.TreasurerID = treasurerID
	c.Treasurer = f.users[treasurerID]
	c.AccessCode = "K7P3QX"
	c.AccessCodeGeneratedAt = generatedAt
	f.classes[c.ID] = &c
	return &c, nil
}

type fakeStore struct {
	storage.Storage
}

func (fakeStore) PublicURL(bucket, key string) string { return testStorageURL + bucket + "/" + key }

func serve(t *testing.T, classes *fakeClasses, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(classes, fakeStore{}).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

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

func assertJSON(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("body = %s\nwant   %s", g, w)
	}
}

func TestCreateClass(t *testing.T) {
	classes := newClasses()
	body := `{"name":"3B","school":"Szkoła Podstawowa nr 12 w Łodzi","requiresApproval":true}`
	got := decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath, body, anna.ID), http.StatusCreated)

	want := map[string]any{
		"id": 1.0, "name": "3B", "school": "Szkoła Podstawowa nr 12 w Łodzi", "requiresApproval": true, "isTreasurer": true,
		"treasurer":  map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Kowalska", "avatarUrl": testStorageURL + "avatars/" + annaAvatar},
		"accessCode": "K7P-3QX", "accessCodeGeneratedAt": "2026-09-03T10:15:00Z",
	}
	assertJSON(t, got, want)
	if c := classes.classes[1]; c == nil || c.TreasurerID != anna.ID {
		t.Fatalf("stored class = %+v, want Treasurer %d", c, anna.ID)
	}
}

func TestCreateClassWithoutApproval(t *testing.T) {
	classes := newClasses()
	body := `{"name":"3B","school":"SP 12","requiresApproval":false}`
	got := decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath, body, anna.ID), http.StatusCreated)

	if got["requiresApproval"] != false || classes.classes[1].RequiresApproval {
		t.Fatalf("requiresApproval = %v, stored %v, want false", got["requiresApproval"], classes.classes[1].RequiresApproval)
	}
}

func TestCreateClassTrimsNames(t *testing.T) {
	body := `{"name":"  3B ","school":" SP 12  ","requiresApproval":true}`
	got := decode[map[string]any](t, serve(t, newClasses(), http.MethodPost, classesPath, body, anna.ID), http.StatusCreated)

	if got["name"] != "3B" || got["school"] != "SP 12" {
		t.Fatalf("name, school = %q, %q, want trimmed", got["name"], got["school"])
	}
}

func TestCreateClassRejected(t *testing.T) {
	tests := map[string]struct {
		body   string
		userID int64
		status int
	}{
		"missing name":              {`{"school":"SP 12","requiresApproval":true}`, anna.ID, http.StatusBadRequest},
		"blank name":                {`{"name":"  ","school":"SP 12","requiresApproval":true}`, anna.ID, http.StatusBadRequest},
		"missing school":            {`{"name":"3B","requiresApproval":true}`, anna.ID, http.StatusBadRequest},
		"blank school":              {`{"name":"3B","school":" ","requiresApproval":true}`, anna.ID, http.StatusBadRequest},
		"missing requiresApproval":  {`{"name":"3B","school":"SP 12"}`, anna.ID, http.StatusBadRequest},
		"requiresApproval not bool": {`{"name":"3B","school":"SP 12","requiresApproval":"yes"}`, anna.ID, http.StatusBadRequest},
		"invalid json":              {`not json`, anna.ID, http.StatusBadRequest},
		"unauthorized":              {`{"name":"3B","school":"SP 12","requiresApproval":true}`, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := newClasses()
			decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath, tt.body, tt.userID), tt.status)

			if len(classes.classes) != 0 {
				t.Fatalf("stored %d classes, want none", len(classes.classes))
			}
		})
	}
}

func TestCreateClassStoreFails(t *testing.T) {
	classes := newClasses()
	classes.err = errors.New("db down")
	body := `{"name":"3B","school":"SP 12","requiresApproval":true}`

	got := decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath, body, anna.ID), http.StatusInternalServerError)
	if got["error"] != "internal server error" {
		t.Fatalf("error = %q, want %q", got["error"], "internal server error")
	}
}

func TestClassResponseHidesAccessCodeFromOthers(t *testing.T) {
	c := &model.Class{ID: 1, Name: "3B", School: "SP 12", TreasurerID: anna.ID, Treasurer: anna, AccessCode: "K7P3QX", AccessCodeGeneratedAt: generatedAt}

	got := NewClassResponse(c, piotr.ID, fakeStore{})
	if got.IsTreasurer || got.AccessCode != nil || got.AccessCodeGeneratedAt != nil {
		t.Fatalf("response for non-treasurer = %+v, want no access code", got)
	}
	body, _ := json.Marshal(got)
	if strings.Contains(string(body), "accessCode") {
		t.Fatalf("JSON for non-treasurer = %s, want no accessCode fields", body)
	}
}
