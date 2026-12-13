package children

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
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	childrenPath   = "/children"
	testStorageURL = "https://storage.test/"
)

var (
	anna  = model.User{ID: 1, FirstName: "Anna", LastName: "Nowak", Email: "anna@example.com"}
	piotr = model.User{ID: 2, FirstName: "Piotr", LastName: "Nowak", Email: "piotr@example.com"}
)

// fakeChildren keeps Children and their Parent links in memory, the way the repository does.
type fakeChildren struct {
	users    map[int64]model.User
	children map[int64]*model.Child
	nextID   int64
}

func newChildren() *fakeChildren {
	return &fakeChildren{
		users:    map[int64]model.User{anna.ID: anna, piotr.ID: piotr},
		children: map[int64]*model.Child{},
	}
}

func (f *fakeChildren) add(c model.Child, parents ...model.User) *model.Child {
	f.nextID++
	c.ID = f.nextID
	c.Parents = parents
	f.children[c.ID] = &c
	return &c
}

func (f *fakeChildren) Create(_ context.Context, parentID int64, c model.Child) (*model.Child, error) {
	return f.add(c, f.users[parentID]), nil
}

func isParent(c *model.Child, userID int64) bool {
	for _, p := range c.Parents {
		if p.ID == userID {
			return true
		}
	}
	return false
}

func (f *fakeChildren) ListByParent(_ context.Context, parentID int64) ([]model.Child, error) {
	var out []model.Child
	for id := int64(1); id <= f.nextID; id++ {
		if c, ok := f.children[id]; ok && isParent(c, parentID) {
			cp := *c
			cp.Parents = nil // the list query does not load Parents
			out = append(out, cp)
		}
	}
	return out, nil
}

func (f *fakeChildren) GetForParent(_ context.Context, id, parentID int64) (*model.Child, error) {
	c, ok := f.children[id]
	if !ok || !isParent(c, parentID) {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *c
	return &cp, nil
}

type fakeStore struct{}

func (fakeStore) PresignPut(context.Context, string, string, string, int64, time.Duration) (string, error) {
	return "", nil
}
func (fakeStore) Copy(context.Context, string, string, string, string) error { return nil }
func (fakeStore) Delete(context.Context, string, string) error               { return nil }
func (fakeStore) PublicURL(bucket, key string) string                        { return testStorageURL + bucket + "/" + key }

func serve(t *testing.T, children *fakeChildren, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(children, fakeStore{}).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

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

func TestCreateChild(t *testing.T) {
	children := newChildren()
	body := `{"firstName":"Ola","lastName":"Nowak","birthDate":"2017-03-09"}`
	got := decode[map[string]any](t, serve(t, children, http.MethodPost, childrenPath, body, anna.ID), http.StatusCreated)

	want := map[string]any{
		"id": 1.0, "firstName": "Ola", "lastName": "Nowak", "birthDate": "2017-03-09", "avatarUrl": nil,
		"parents": []any{map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Nowak", "avatarUrl": nil}},
	}
	assertJSON(t, got, want)
	if c := children.children[1]; c == nil || !c.BirthDate.Equal(time.Date(2017, 3, 9, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("stored child = %+v, want birth date 2017-03-09", c)
	}
}

func TestCreateChildRejected(t *testing.T) {
	dayAfterTomorrow := time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly)
	tests := map[string]struct {
		body   string
		userID int64
		status int
	}{
		"missing first name":    {`{"lastName":"Nowak","birthDate":"2017-03-09"}`, anna.ID, http.StatusBadRequest},
		"blank first name":      {`{"firstName":"  ","lastName":"Nowak","birthDate":"2017-03-09"}`, anna.ID, http.StatusBadRequest},
		"missing last name":     {`{"firstName":"Ola","birthDate":"2017-03-09"}`, anna.ID, http.StatusBadRequest},
		"missing birth date":    {`{"firstName":"Ola","lastName":"Nowak"}`, anna.ID, http.StatusBadRequest},
		"birth date not a date": {`{"firstName":"Ola","lastName":"Nowak","birthDate":"09.03.2017"}`, anna.ID, http.StatusBadRequest},
		"birth date with time":  {`{"firstName":"Ola","lastName":"Nowak","birthDate":"2017-03-09T10:00:00Z"}`, anna.ID, http.StatusBadRequest},
		"birth date in future":  {`{"firstName":"Ola","lastName":"Nowak","birthDate":"` + dayAfterTomorrow + `"}`, anna.ID, http.StatusBadRequest},
		"invalid json":          {`not json`, anna.ID, http.StatusBadRequest},
		"unauthorized":          {`{"firstName":"Ola","lastName":"Nowak","birthDate":"2017-03-09"}`, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			children := newChildren()
			decode[map[string]any](t, serve(t, children, http.MethodPost, childrenPath, tt.body, tt.userID), tt.status)

			if len(children.children) != 0 {
				t.Fatalf("stored %d children, want none", len(children.children))
			}
		})
	}
}

func TestCreateChildBornToday(t *testing.T) {
	// "Today" anywhere on Earth must be accepted, including where it is already tomorrow in UTC.
	for _, today := range []time.Time{time.Now().UTC(), time.Now().Add(13 * time.Hour)} {
		body := `{"firstName":"Ola","lastName":"Nowak","birthDate":"` + today.Format(time.DateOnly) + `"}`
		decode[map[string]any](t, serve(t, newChildren(), http.MethodPost, childrenPath, body, anna.ID), http.StatusCreated)
	}
}

func TestCreateChildTrimsNames(t *testing.T) {
	children := newChildren()
	body := `{"firstName":"  Ola ","lastName":" Nowak","birthDate":"2017-03-09"}`
	got := decode[map[string]any](t, serve(t, children, http.MethodPost, childrenPath, body, anna.ID), http.StatusCreated)

	if got["firstName"] != "Ola" || got["lastName"] != "Nowak" {
		t.Fatalf("names = %q %q, want trimmed", got["firstName"], got["lastName"])
	}
}

func TestListChildren(t *testing.T) {
	children := newChildren()
	avatarID := "ola"
	children.add(model.Child{FirstName: "Ola", LastName: "Nowak", BirthDate: time.Date(2017, 3, 9, 0, 0, 0, 0, time.UTC), AvatarID: &avatarID}, anna, piotr)
	children.add(model.Child{FirstName: "Jan", LastName: "Kowalski", BirthDate: time.Date(2016, 1, 2, 0, 0, 0, 0, time.UTC)}, piotr)
	children.add(model.Child{FirstName: "Ewa", LastName: "Nowak", BirthDate: time.Date(2019, 12, 31, 0, 0, 0, 0, time.UTC)}, anna)

	got := decode[[]map[string]any](t, serve(t, children, http.MethodGet, childrenPath, "", anna.ID), http.StatusOK)

	want := []map[string]any{
		{"id": 1.0, "firstName": "Ola", "lastName": "Nowak", "birthDate": "2017-03-09", "avatarUrl": testStorageURL + "avatars/ola"},
		{"id": 3.0, "firstName": "Ewa", "lastName": "Nowak", "birthDate": "2019-12-31", "avatarUrl": nil},
	}
	assertJSON(t, got, want)
}

func TestListChildrenEmpty(t *testing.T) {
	rec := serve(t, newChildren(), http.MethodGet, childrenPath, "", anna.ID)

	if rec.Code != http.StatusOK || rec.Body.String() != "[]" {
		t.Fatalf("got %d %q, want 200 []", rec.Code, rec.Body.String())
	}
}

func TestGetChild(t *testing.T) {
	children := newChildren()
	avatarID := "piotr"
	p := piotr
	p.AvatarID = &avatarID
	children.add(model.Child{FirstName: "Ola", LastName: "Nowak", BirthDate: time.Date(2017, 3, 9, 0, 0, 0, 0, time.UTC)}, anna, p)

	got := decode[map[string]any](t, serve(t, children, http.MethodGet, childrenPath+"/1", "", piotr.ID), http.StatusOK)

	want := map[string]any{
		"id": 1.0, "firstName": "Ola", "lastName": "Nowak", "birthDate": "2017-03-09", "avatarUrl": nil,
		"parents": []any{
			map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Nowak", "avatarUrl": nil},
			map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": testStorageURL + "avatars/piotr"},
		},
	}
	assertJSON(t, got, want)
}

func TestGetChildRejected(t *testing.T) {
	children := newChildren()
	children.add(model.Child{FirstName: "Jan", LastName: "Kowalski", BirthDate: time.Date(2016, 1, 2, 0, 0, 0, 0, time.UTC)}, piotr)

	tests := map[string]struct {
		path   string
		userID int64
		status int
	}{
		"not a parent":      {childrenPath + "/1", anna.ID, http.StatusNotFound},
		"missing child":     {childrenPath + "/99", piotr.ID, http.StatusNotFound},
		"id not number":     {childrenPath + "/abc", piotr.ID, http.StatusNotFound},
		"unauthorized":      {childrenPath + "/1", 0, http.StatusUnauthorized},
		"list unauthorized": {childrenPath, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := decode[map[string]any](t, serve(t, children, http.MethodGet, tt.path, "", tt.userID), tt.status)

			if tt.status == http.StatusNotFound && got["error"] != "child not found" {
				t.Fatalf("error = %q, want %q", got["error"], "child not found")
			}
		})
	}
}

func assertJSON(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("body = %s\nwant   %s", g, w)
	}
}
