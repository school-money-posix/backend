package children

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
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
	marek = model.User{ID: 3, FirstName: "Marek", LastName: "Wójcik", Email: "marek@example.com"}
)

// fakeChildren keeps Children and their Parent links in memory, the way the repository does.
type fakeChildren struct {
	// avatarGone makes SetAvatarID act as if the Child was deleted after the Parent check.
	avatarGone bool
	users      map[int64]model.User
	children   map[int64]*model.Child
	nextID     int64
}

func newChildren() *fakeChildren {
	return &fakeChildren{
		users:    map[int64]model.User{anna.ID: anna, piotr.ID: piotr, marek.ID: marek},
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

func (f *fakeChildren) SetDetails(_ context.Context, id int64, c model.Child) error {
	stored, ok := f.children[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	stored.FirstName, stored.LastName, stored.BirthDate = c.FirstName, c.LastName, c.BirthDate
	return nil
}

func (f *fakeChildren) Delete(_ context.Context, id int64) (*string, error) {
	c, ok := f.children[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	delete(f.children, id)
	return c.AvatarID, nil
}

// GetByEmail makes fakeChildren the Users store too, so both share one set of Users.
func (f *fakeChildren) GetByEmail(_ context.Context, email string) (*model.User, error) {
	for _, u := range f.users {
		if u.Email == util.NormalizeEmail(email) {
			return &u, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeChildren) AddParent(_ context.Context, childID, userID int64) error {
	c, ok := f.children[childID]
	if !ok {
		return gorm.ErrForeignKeyViolated
	}
	if isParent(c, userID) {
		return gorm.ErrDuplicatedKey
	}
	c.Parents = append(c.Parents, f.users[userID])
	return nil
}

func (f *fakeChildren) SetAvatarID(_ context.Context, id int64, avatarID *string) (*string, error) {
	c, ok := f.children[id]
	if !ok || f.avatarGone {
		return nil, gorm.ErrRecordNotFound
	}
	old := c.AvatarID
	c.AvatarID = avatarID
	return old, nil
}

func (f *fakeChildren) GetForParent(_ context.Context, id, parentID int64) (*model.Child, error) {
	c, ok := f.children[id]
	if !ok || !isParent(c, parentID) {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *c
	return &cp, nil
}

// fakeStore keeps "bucket/key" of every stored object and the last presigned upload.
type fakeStore struct {
	objects   map[string]bool
	presigned string
}

func (f *fakeStore) PresignPut(_ context.Context, bucket, key, _ string, _ int64, _ time.Duration) (string, error) {
	f.presigned = bucket + "/" + key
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

func (f *fakeStore) PublicURL(bucket, key string) string { return testStorageURL + bucket + "/" + key }

func serve(t *testing.T, children *fakeChildren, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	return serveWith(t, children, &fakeStore{}, method, path, body, userID)
}

func serveWith(t *testing.T, children *fakeChildren, store *fakeStore, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(children, children, store).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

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

func olaWithParents(children *fakeChildren, avatarID *string) {
	children.add(model.Child{FirstName: "Ola", LastName: "Nowak", BirthDate: time.Date(2017, 3, 9, 0, 0, 0, 0, time.UTC), AvatarID: avatarID}, anna, piotr)
}

func TestUpdateChild(t *testing.T) {
	children := newChildren()
	olaWithParents(children, nil)
	body := `{"firstName":" Aleksandra","lastName":"Nowak-Kowalska","birthDate":"2017-03-10"}`
	got := decode[map[string]any](t, serve(t, children, http.MethodPut, childrenPath+"/1", body, piotr.ID), http.StatusOK)

	want := map[string]any{
		"id": 1.0, "firstName": "Aleksandra", "lastName": "Nowak-Kowalska", "birthDate": "2017-03-10", "avatarUrl": nil,
		"parents": []any{
			map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Nowak", "avatarUrl": nil},
			map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil},
		},
	}
	assertJSON(t, got, want)
	// The other Parent sees the change.
	assertJSON(t, decode[map[string]any](t, serve(t, children, http.MethodGet, childrenPath+"/1", "", anna.ID), http.StatusOK), want)
}

func TestUpdateChildRejected(t *testing.T) {
	children := newChildren()
	olaWithParents(children, nil)
	children.add(model.Child{FirstName: "Jan", LastName: "Kowalski", BirthDate: time.Date(2016, 1, 2, 0, 0, 0, 0, time.UTC)}, piotr)
	valid := `{"firstName":"Aleksandra","lastName":"Nowak","birthDate":"2017-03-10"}`

	tests := map[string]struct {
		path   string
		body   string
		userID int64
		status int
	}{
		"blank last name":        {childrenPath + "/1", `{"firstName":"Ola","lastName":" ","birthDate":"2017-03-09"}`, anna.ID, http.StatusBadRequest},
		"missing birth date":     {childrenPath + "/1", `{"firstName":"Ola","lastName":"Nowak"}`, anna.ID, http.StatusBadRequest},
		"birth date in future":   {childrenPath + "/1", `{"firstName":"Ola","lastName":"Nowak","birthDate":"2999-01-01"}`, anna.ID, http.StatusBadRequest},
		"not a parent":           {childrenPath + "/2", valid, anna.ID, http.StatusNotFound},
		"not a parent, bad body": {childrenPath + "/2", `{"firstName":""}`, anna.ID, http.StatusNotFound},
		"invalid json":           {childrenPath + "/1", `not json`, anna.ID, http.StatusBadRequest},
		"missing child":          {childrenPath + "/99", valid, anna.ID, http.StatusNotFound},
		"unauthorized":           {childrenPath + "/1", valid, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			decode[map[string]any](t, serve(t, children, http.MethodPut, tt.path, tt.body, tt.userID), tt.status)

			if c := children.children[1]; c.FirstName != "Ola" || c.BirthDate.Day() != 9 {
				t.Fatalf("child changed to %+v", c)
			}
			if c := children.children[2]; c.FirstName != "Jan" {
				t.Fatalf("other child changed to %+v", c)
			}
		})
	}
}

func TestDeleteChild(t *testing.T) {
	avatarID := "ola"
	tests := map[string]struct {
		avatarID *string
		want     map[string]bool
	}{
		"with avatar":    {&avatarID, map[string]bool{"avatars/other": true}},
		"without avatar": {nil, map[string]bool{"avatars/ola": true, "avatars/other": true}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			children := newChildren()
			olaWithParents(children, tt.avatarID)
			store := &fakeStore{objects: map[string]bool{"avatars/ola": true, "avatars/other": true}}

			rec := serveWith(t, children, store, http.MethodDelete, childrenPath+"/1", "", piotr.ID)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}

			for _, parent := range []int64{anna.ID, piotr.ID} {
				decode[map[string]any](t, serve(t, children, http.MethodGet, childrenPath+"/1", "", parent), http.StatusNotFound)
			}
			if !maps.Equal(store.objects, tt.want) {
				t.Fatalf("objects = %v, want %v", store.objects, tt.want)
			}
		})
	}
}

func TestDeleteChildRejected(t *testing.T) {
	children := newChildren()
	children.add(model.Child{FirstName: "Jan", LastName: "Kowalski", BirthDate: time.Date(2016, 1, 2, 0, 0, 0, 0, time.UTC)}, piotr)

	tests := map[string]struct {
		path   string
		userID int64
		status int
	}{
		"not a parent":  {childrenPath + "/1", anna.ID, http.StatusNotFound},
		"missing child": {childrenPath + "/99", piotr.ID, http.StatusNotFound},
		"unauthorized":  {childrenPath + "/1", 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			decode[map[string]any](t, serve(t, children, http.MethodDelete, tt.path, "", tt.userID), tt.status)

			if _, ok := children.children[1]; !ok {
				t.Fatal("child was deleted")
			}
		})
	}
}

func parentsPath(childID int) string {
	return childrenPath + "/" + strconv.Itoa(childID) + "/parents"
}

func TestAddParent(t *testing.T) {
	children := newChildren()
	children.add(model.Child{FirstName: "Ola", LastName: "Nowak", BirthDate: time.Date(2017, 3, 9, 0, 0, 0, 0, time.UTC)}, anna)

	rec := serve(t, children, http.MethodPost, childrenPath+"/1/parents", `{"email":"Piotr@Example.com"}`, anna.ID)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}

	// The new Parent sees the Child at once, and both are listed as Parents.
	list := decode[[]map[string]any](t, serve(t, children, http.MethodGet, childrenPath, "", piotr.ID), http.StatusOK)
	if len(list) != 1 || list[0]["id"] != 1.0 {
		t.Fatalf("new parent's children = %v, want child 1", list)
	}
	got := decode[map[string]any](t, serve(t, children, http.MethodGet, childrenPath+"/1", "", piotr.ID), http.StatusOK)
	assertJSON(t, got["parents"], []any{
		map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Nowak", "avatarUrl": nil},
		map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil},
	})
}

func TestAddParentRejected(t *testing.T) {
	tests := map[string]struct {
		path   string
		body   string
		userID int64
		status int
		error  string
	}{
		"unknown email":          {parentsPath(1), `{"email":"nobody@example.com"}`, anna.ID, http.StatusNotFound, "user not found"},
		"already a parent":       {parentsPath(1), `{"email":"marek@example.com"}`, anna.ID, http.StatusConflict, "user is already a parent of this child"},
		"yourself":               {parentsPath(1), `{"email":"anna@example.com"}`, anna.ID, http.StatusConflict, "user is already a parent of this child"},
		"malformed email":        {parentsPath(1), `{"email":"piotr"}`, anna.ID, http.StatusBadRequest, ""},
		"email with spaces":      {parentsPath(1), `{"email":" piotr@example.com "}`, anna.ID, http.StatusBadRequest, ""},
		"missing email":          {parentsPath(1), `{}`, anna.ID, http.StatusBadRequest, ""},
		"not a parent":           {parentsPath(2), `{"email":"anna@example.com"}`, anna.ID, http.StatusNotFound, "child not found"},
		"not a parent, bad body": {parentsPath(2), `{}`, anna.ID, http.StatusNotFound, "child not found"},
		"missing child":          {parentsPath(99), `{"email":"piotr@example.com"}`, anna.ID, http.StatusNotFound, "child not found"},
		"unauthorized":           {parentsPath(1), `{"email":"piotr@example.com"}`, 0, http.StatusUnauthorized, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			children := newChildren()
			children.add(model.Child{FirstName: "Ola", LastName: "Nowak", BirthDate: time.Date(2017, 3, 9, 0, 0, 0, 0, time.UTC)}, anna, marek)
			children.add(model.Child{FirstName: "Jan", LastName: "Kowalski", BirthDate: time.Date(2016, 1, 2, 0, 0, 0, 0, time.UTC)}, piotr)

			got := decode[map[string]any](t, serve(t, children, http.MethodPost, tt.path, tt.body, tt.userID), tt.status)

			if tt.error != "" && got["error"] != tt.error {
				t.Fatalf("error = %q, want %q", got["error"], tt.error)
			}
			if n := len(children.children[1].Parents); n != 2 {
				t.Fatalf("child 1 has %d parents, want 2", n)
			}
			if n := len(children.children[2].Parents); n != 1 {
				t.Fatalf("child 2 has %d parents, want 1", n)
			}
		})
	}
}

// Each Parent stages a Child avatar under their own key.
const (
	annaStaged  = "uploads/child-avatars/1/1"
	piotrStaged = "uploads/child-avatars/1/2"
)

// avatarFixture: Child 1 (Parents Anna and Piotr) with avatar "old", Child 2 (Parent Piotr only).
func avatarFixture() *fakeChildren {
	children := newChildren()
	oldID := "old"
	olaWithParents(children, &oldID)
	children.add(model.Child{FirstName: "Jan", LastName: "Kowalski", BirthDate: time.Date(2016, 1, 2, 0, 0, 0, 0, time.UTC)}, piotr)
	return children
}

func TestRequestChildAvatarUpload(t *testing.T) {
	children, store := avatarFixture(), &fakeStore{}
	body := `{"contentType":"image/png","size":1048576}`
	got := decode[map[string]any](t, serveWith(t, children, store, http.MethodPost, childrenPath+"/1/avatar/upload-url", body, anna.ID), http.StatusOK)

	if want := testStorageURL + "upload/" + annaStaged; got["uploadUrl"] != want {
		t.Fatalf("uploadUrl = %q, want %q", got["uploadUrl"], want)
	}
	if got := *children.children[1].AvatarID; got != "old" {
		t.Fatalf("avatar id = %q, want it unchanged until the upload is confirmed", got)
	}
}

func TestRequestChildAvatarUploadRejected(t *testing.T) {
	valid := `{"contentType":"image/jpeg","size":100}`
	tests := map[string]struct {
		path   string
		body   string
		userID int64
		status int
	}{
		"unsupported type":       {childrenPath + "/1/avatar/upload-url", `{"contentType":"image/gif","size":100}`, anna.ID, http.StatusBadRequest},
		"over 1 MiB":             {childrenPath + "/1/avatar/upload-url", `{"contentType":"image/png","size":1048577}`, anna.ID, http.StatusBadRequest},
		"not a parent":           {childrenPath + "/2/avatar/upload-url", valid, anna.ID, http.StatusNotFound},
		"not a parent, bad body": {childrenPath + "/2/avatar/upload-url", `{}`, anna.ID, http.StatusNotFound},
		"missing child":          {childrenPath + "/99/avatar/upload-url", valid, anna.ID, http.StatusNotFound},
		"unauthorized":           {childrenPath + "/1/avatar/upload-url", valid, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			decode[map[string]any](t, serveWith(t, avatarFixture(), store, http.MethodPost, tt.path, tt.body, tt.userID), tt.status)

			if store.presigned != "" {
				t.Fatalf("presigned %q, want nothing presigned", store.presigned)
			}
		})
	}
}

func TestConfirmChildAvatarUpload(t *testing.T) {
	children := avatarFixture()
	store := &fakeStore{objects: map[string]bool{piotrStaged: true, annaStaged: true, "avatars/old": true, "uploads/avatars/1": true}}
	rec := serveWith(t, children, store, http.MethodPost, childrenPath+"/1/avatar/uploaded", "", piotr.ID)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}

	newID := children.children[1].AvatarID
	if newID == nil || *newID == "old" {
		t.Fatal("avatar id was not replaced")
	}
	// The old avatar and the staged file are gone; the other Parent's and a User's staged files are untouched.
	if want := map[string]bool{"avatars/" + *newID: true, annaStaged: true, "uploads/avatars/1": true}; !maps.Equal(store.objects, want) {
		t.Fatalf("objects = %v, want %v", store.objects, want)
	}
	got := decode[map[string]any](t, serve(t, children, http.MethodGet, childrenPath+"/1", "", anna.ID), http.StatusOK)
	if want := testStorageURL + "avatars/" + *newID; got["avatarUrl"] != want {
		t.Fatalf("avatarUrl = %q, want %q", got["avatarUrl"], want)
	}
}

func TestConfirmChildAvatarUploadRejected(t *testing.T) {
	tests := map[string]struct {
		path   string
		staged map[string]bool
		userID int64
		status int
	}{
		"file is not uploaded":  {childrenPath + "/1/avatar/uploaded", nil, anna.ID, http.StatusConflict},
		"other parent's upload": {childrenPath + "/1/avatar/uploaded", map[string]bool{annaStaged: true}, piotr.ID, http.StatusConflict},
		"not a parent":          {childrenPath + "/2/avatar/uploaded", map[string]bool{"uploads/child-avatars/2/1": true}, anna.ID, http.StatusNotFound},
		"missing child":         {childrenPath + "/99/avatar/uploaded", nil, anna.ID, http.StatusNotFound},
		"unauthorized":          {childrenPath + "/1/avatar/uploaded", map[string]bool{annaStaged: true}, 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			children := avatarFixture()
			objects := map[string]bool{"avatars/old": true}
			maps.Copy(objects, tt.staged)
			want := maps.Clone(objects)
			store := &fakeStore{objects: objects}
			decode[map[string]any](t, serveWith(t, children, store, http.MethodPost, tt.path, "", tt.userID), tt.status)

			if got := *children.children[1].AvatarID; got != "old" {
				t.Fatalf("avatar id = %q, want %q", got, "old")
			}
			if children.children[2].AvatarID != nil {
				t.Fatal("other child's avatar was set")
			}
			if !maps.Equal(store.objects, want) {
				t.Fatalf("objects = %v, want %v", store.objects, want)
			}
		})
	}
}

func TestDeleteChildAvatar(t *testing.T) {
	children := avatarFixture()
	store := &fakeStore{objects: map[string]bool{"avatars/old": true, "avatars/other": true}}
	rec := serveWith(t, children, store, http.MethodDelete, childrenPath+"/1/avatar", "", anna.ID)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}

	if got := children.children[1].AvatarID; got != nil {
		t.Fatalf("avatar id = %q, want nil", *got)
	}
	if want := map[string]bool{"avatars/other": true}; !maps.Equal(store.objects, want) {
		t.Fatalf("objects = %v, want %v", store.objects, want)
	}
}

func TestDeleteChildAvatarRejected(t *testing.T) {
	tests := map[string]struct {
		path   string
		userID int64
		status int
	}{
		"not a parent":  {childrenPath + "/2/avatar", anna.ID, http.StatusNotFound},
		"missing child": {childrenPath + "/99/avatar", anna.ID, http.StatusNotFound},
		"unauthorized":  {childrenPath + "/1/avatar", 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			children := avatarFixture()
			store := &fakeStore{objects: map[string]bool{"avatars/old": true}}
			decode[map[string]any](t, serveWith(t, children, store, http.MethodDelete, tt.path, "", tt.userID), tt.status)

			if got := children.children[1].AvatarID; got == nil || *got != "old" {
				t.Fatalf("avatar id = %v, want %q", got, "old")
			}
			if !store.objects["avatars/old"] {
				t.Fatal("avatar file was deleted")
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

func TestChildAvatarChildGone(t *testing.T) {
	tests := map[string]struct {
		method, path string
		want         map[string]bool
	}{
		"confirm": {http.MethodPost, childrenPath + "/1/avatar/uploaded", map[string]bool{annaStaged: true, "avatars/old": true}},
		"delete":  {http.MethodDelete, childrenPath + "/1/avatar", map[string]bool{annaStaged: true, "avatars/old": true}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			children := avatarFixture()
			children.avatarGone = true
			store := &fakeStore{objects: map[string]bool{annaStaged: true, "avatars/old": true}}
			got := decode[map[string]any](t, serveWith(t, children, store, tt.method, tt.path, "", anna.ID), http.StatusNotFound)

			if got["error"] != "child not found" {
				t.Fatalf("error = %q, want %q", got["error"], "child not found")
			}
			if !maps.Equal(store.objects, tt.want) {
				t.Fatalf("objects = %v, want %v", store.objects, tt.want)
			}
		})
	}
}
