package classes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	classesPath    = "/classes"
	zosiaID        = int64(10)
	testStorageURL = "https://storage.test/"
)

var (
	annaAvatar    = "anna-avatar"
	anna          = model.User{ID: 1, FirstName: "Anna", LastName: "Kowalska", Email: "anna@example.com", AvatarID: &annaAvatar}
	piotr         = model.User{ID: 2, FirstName: "Piotr", LastName: "Nowak", Email: "piotr@example.com"}
	marek         = model.User{ID: 3, FirstName: "Marek", LastName: "Wójcik", Email: "marek@example.com"}
	generatedAt   = time.Date(2026, 9, 3, 10, 15, 0, 0, time.UTC)
	regeneratedAt = time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
)

type fakeClasses struct {
	err           error
	regenerateErr error
	joinErr       error
	requestsErr   error
	requests      []model.ClassMembership
	approved      []int64
	children      []model.ClassMembership
	childrenErr   error
	members       map[int64]bool
	users         map[int64]model.User
	classes       map[int64]*model.Class
	nextID        int64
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

func (f *fakeClasses) add(name string, treasurer model.User) *model.Class {
	c, _ := f.Create(context.Background(), treasurer.ID, model.Class{Name: name, School: "SP 12", RequiresApproval: true})
	return c
}

func (f *fakeClasses) ListForUser(_ context.Context, userID int64) ([]model.Class, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []model.Class
	for id := int64(1); id <= f.nextID; id++ {
		if c, ok := f.classes[id]; ok && c.TreasurerID == userID {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (f *fakeClasses) GetForUser(_ context.Context, id, userID int64) (*model.Class, error) {
	if f.err != nil {
		return nil, f.err
	}
	c, ok := f.classes[id]
	if !ok || (c.TreasurerID != userID && !f.members[userID]) {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *c
	return &cp, nil
}

func (f *fakeClasses) RegenerateAccessCode(_ context.Context, id int64) (*model.Class, error) {
	if f.regenerateErr != nil {
		return nil, f.regenerateErr
	}
	c, ok := f.classes[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	c.AccessCode = "N3W4CD"
	c.AccessCodeGeneratedAt = regeneratedAt
	cp := *c
	cp.Treasurer = model.User{}
	return &cp, nil
}

func (f *fakeClasses) Join(_ context.Context, childID, requestedByID int64, accessCode string) (*model.ClassMembership, error) {
	if f.joinErr != nil {
		return nil, f.joinErr
	}
	for _, c := range f.classes {
		if c.AccessCode != accessCode {
			continue
		}
		m := model.ClassMembership{ChildID: childID, ClassID: c.ID, Class: *c, RequestedByID: requestedByID, RequestedAt: generatedAt}
		if !c.RequiresApproval {
			m.JoinedAt = &generatedAt
		}
		return &m, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeClasses) ListJoinRequests(_ context.Context, classID int64) ([]model.ClassMembership, error) {
	return f.requests, f.requestsErr
}

func (f *fakeClasses) ApproveJoinRequest(_ context.Context, classID, childID int64) error {
	if err := f.takeRequest(classID, childID); err != nil {
		return err
	}
	f.approved = append(f.approved, childID)
	return nil
}

func (f *fakeClasses) RejectJoinRequest(_ context.Context, classID, childID int64) error {
	return f.takeRequest(classID, childID)
}

func (f *fakeClasses) takeRequest(classID, childID int64) error {
	if f.requestsErr != nil {
		return f.requestsErr
	}
	for i, m := range f.requests {
		if m.ClassID == classID && m.ChildID == childID {
			f.requests = slices.Delete(f.requests, i, i+1)
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeClasses) ListChildren(_ context.Context, classID int64) ([]model.ClassMembership, error) {
	return f.children, f.childrenErr
}

func (f *fakeClasses) RemoveChild(_ context.Context, classID, childID int64) error {
	if f.childrenErr != nil {
		return f.childrenErr
	}
	for i, m := range f.children {
		if m.ClassID == classID && m.ChildID == childID {
			f.children = slices.Delete(f.children, i, i+1)
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

type fakeChildren map[int64]int64

func (f fakeChildren) GetForParent(_ context.Context, id, parentID int64) (*model.Child, error) {
	if f[id] != parentID {
		return nil, gorm.ErrRecordNotFound
	}
	return &model.Child{ID: id}, nil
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
	NewHandler(classes, fakeChildren{zosiaID: anna.ID}, fakeStore{}).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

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
		"childrenCount": 0.0, "myChildren": []any{},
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

func TestClassResponseShowsOwnChildren(t *testing.T) {
	c := &model.Class{ID: 1, ChildrenCount: 24, Memberships: []model.ClassMembership{
		{Child: model.Child{ID: 10, FirstName: "Zosia", LastName: "Kowalska", AvatarID: &annaAvatar}, JoinedAt: &generatedAt},
		{Child: model.Child{ID: 11, FirstName: "Antek", LastName: "Kowalski"}},
	}}

	got := NewClassResponse(c, anna.ID, fakeStore{})
	if got.ChildrenCount != 24 {
		t.Fatalf("childrenCount = %d, want 24", got.ChildrenCount)
	}
	avatarURL := testStorageURL + "avatars/" + annaAvatar
	assertJSON(t, got.MyChildren, []MyChildResponse{
		{ID: 10, FirstName: "Zosia", LastName: "Kowalska", AvatarURL: &avatarURL, Status: model.MembershipStatusActive},
		{ID: 11, FirstName: "Antek", LastName: "Kowalski", Status: model.MembershipStatusPending},
	})
}

func TestListClasses(t *testing.T) {
	classes := newClasses()
	classes.add("3B", anna)
	classes.add("2A", piotr)
	classes.add("1A", anna)

	got := decode[[]map[string]any](t, serve(t, classes, http.MethodGet, classesPath, "", anna.ID), http.StatusOK)

	if len(got) != 2 || got[0]["name"] != "3B" || got[1]["name"] != "1A" {
		t.Fatalf("classes = %v, want 3B and 1A", got)
	}
	if got[0]["isTreasurer"] != true || got[0]["accessCode"] != "K7P-3QX" {
		t.Fatalf("class = %v, want the treasurer view with the access code", got[0])
	}
}

func TestListClassesEmpty(t *testing.T) {
	rec := serve(t, newClasses(), http.MethodGet, classesPath, "", anna.ID)

	if rec.Code != http.StatusOK || rec.Body.String() != "[]" {
		t.Fatalf("response = %d %q, want 200 []", rec.Code, rec.Body.String())
	}
}

func TestListClassesRejected(t *testing.T) {
	decode[map[string]any](t, serve(t, newClasses(), http.MethodGet, classesPath, "", 0), http.StatusUnauthorized)

	classes := newClasses()
	classes.err = errors.New("db down")
	decode[map[string]any](t, serve(t, classes, http.MethodGet, classesPath, "", anna.ID), http.StatusInternalServerError)
}

func TestGetClass(t *testing.T) {
	classes := newClasses()
	classes.add("3B", anna)

	got := decode[map[string]any](t, serve(t, classes, http.MethodGet, classesPath+"/1", "", anna.ID), http.StatusOK)

	want := map[string]any{
		"id": 1.0, "name": "3B", "school": "SP 12", "requiresApproval": true, "isTreasurer": true,
		"treasurer":  map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Kowalska", "avatarUrl": testStorageURL + "avatars/" + annaAvatar},
		"accessCode": "K7P-3QX", "accessCodeGeneratedAt": "2026-09-03T10:15:00Z",
		"childrenCount": 0.0, "myChildren": []any{},
	}
	assertJSON(t, got, want)
}

func TestGetClassRejected(t *testing.T) {
	tests := map[string]struct {
		path   string
		userID int64
		err    error
		status int
	}{
		"other user's class": {classesPath + "/1", piotr.ID, nil, http.StatusNotFound},
		"missing class":      {classesPath + "/99", anna.ID, nil, http.StatusNotFound},
		"id not a number":    {classesPath + "/abc", anna.ID, nil, http.StatusNotFound},
		"unauthorized":       {classesPath + "/1", 0, nil, http.StatusUnauthorized},
		"store fails":        {classesPath + "/1", anna.ID, errors.New("db down"), http.StatusInternalServerError},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := newClasses()
			classes.add("3B", anna)
			classes.err = tt.err

			decode[map[string]any](t, serve(t, classes, http.MethodGet, tt.path, "", tt.userID), tt.status)
		})
	}
}

func TestRegenerateAccessCode(t *testing.T) {
	classes := newClasses()
	classes.add("3B", anna)

	got := decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath+"/1/access-code", "", anna.ID), http.StatusOK)

	want := map[string]any{
		"id": 1.0, "name": "3B", "school": "SP 12", "requiresApproval": true, "isTreasurer": true,
		"treasurer":  map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Kowalska", "avatarUrl": testStorageURL + "avatars/" + annaAvatar},
		"accessCode": "N3W-4CD", "accessCodeGeneratedAt": "2026-12-16T08:00:00Z",
		"childrenCount": 0.0, "myChildren": []any{},
	}
	assertJSON(t, got, want)
}

func TestRegenerateAccessCodeRejected(t *testing.T) {
	tests := map[string]struct {
		path          string
		userID        int64
		regenerateErr error
		status        int
	}{
		"member who is not the treasurer": {classesPath + "/1/access-code", piotr.ID, nil, http.StatusForbidden},
		"other user's class":              {classesPath + "/1/access-code", marek.ID, nil, http.StatusNotFound},
		"missing class":                   {classesPath + "/99/access-code", anna.ID, nil, http.StatusNotFound},
		"id not a number":                 {classesPath + "/abc/access-code", anna.ID, nil, http.StatusNotFound},
		"class gone meanwhile":            {classesPath + "/1/access-code", anna.ID, gorm.ErrRecordNotFound, http.StatusNotFound},
		"store fails":                     {classesPath + "/1/access-code", anna.ID, errors.New("db down"), http.StatusInternalServerError},
		"unauthorized":                    {classesPath + "/1/access-code", 0, nil, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := newClasses()
			classes.add("3B", anna)
			classes.members = map[int64]bool{piotr.ID: true}
			classes.regenerateErr = tt.regenerateErr

			decode[map[string]any](t, serve(t, classes, http.MethodPost, tt.path, "", tt.userID), tt.status)

			if code := classes.classes[1].AccessCode; code != "K7P3QX" {
				t.Fatalf("access code = %q, want unchanged K7P3QX", code)
			}
		})
	}
}

func TestJoinClass(t *testing.T) {
	for status, requiresApproval := range map[string]bool{"pending": true, "active": false} {
		t.Run(status, func(t *testing.T) {
			classes := newClasses()
			classes.add("3B", piotr).RequiresApproval = requiresApproval

			got := decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath+"/join", `{"childId":10,"accessCode":"k7p-3qx"}`, anna.ID), http.StatusCreated)

			assertJSON(t, got, map[string]any{"id": 1.0, "name": "3B", "school": "SP 12", "status": status})
		})
	}
}

func TestJoinClassRejected(t *testing.T) {
	valid := `{"childId":10,"accessCode":"K7P-3QX"}`
	tests := map[string]struct {
		body    string
		userID  int64
		joinErr error
		status  int
	}{
		"missing child":        {`{"accessCode":"K7P-3QX"}`, anna.ID, nil, http.StatusBadRequest},
		"missing code":         {`{"childId":10}`, anna.ID, nil, http.StatusBadRequest},
		"other user's child":   {valid, piotr.ID, nil, http.StatusNotFound},
		"wrong code":           {`{"childId":10,"accessCode":"AAA-AAA"}`, anna.ID, nil, http.StatusNotFound},
		"already in a class":   {valid, anna.ID, gorm.ErrDuplicatedKey, http.StatusConflict},
		"child gone meanwhile": {valid, anna.ID, gorm.ErrForeignKeyViolated, http.StatusNotFound},
		"store fails":          {valid, anna.ID, errors.New("db down"), http.StatusInternalServerError},
		"unauthorized":         {valid, 0, nil, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := newClasses()
			classes.add("3B", piotr)
			classes.joinErr = tt.joinErr

			decode[map[string]any](t, serve(t, classes, http.MethodPost, classesPath+"/join", tt.body, tt.userID), tt.status)
		})
	}
}

func classWithJoinRequest() *fakeClasses {
	classes := newClasses()
	classes.add("3B", anna)
	classes.requests = []model.ClassMembership{{
		ClassID: 1, ChildID: 20, Child: model.Child{ID: 20, FirstName: "Maja", LastName: "Nowak"}, RequestedBy: piotr, RequestedAt: generatedAt,
	}}
	return classes
}

func TestListJoinRequests(t *testing.T) {
	got := decode[[]map[string]any](t, serve(t, classWithJoinRequest(), http.MethodGet, classesPath+"/1/join-requests", "", anna.ID), http.StatusOK)

	assertJSON(t, got, []map[string]any{{
		"child":       map[string]any{"id": 20.0, "firstName": "Maja", "lastName": "Nowak", "avatarUrl": nil},
		"requestedBy": map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil},
		"requestedAt": "2026-09-03T10:15:00Z",
	}})
}

func TestDecideJoinRequest(t *testing.T) {
	tests := map[string]struct {
		method   string
		path     string
		approved []int64
	}{
		"approve": {http.MethodPost, classesPath + "/1/join-requests/20/approve", []int64{20}},
		"reject":  {http.MethodDelete, classesPath + "/1/join-requests/20", nil},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := classWithJoinRequest()

			rec := serve(t, classes, tt.method, tt.path, "", anna.ID)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
			}
			if len(classes.requests) != 0 || !slices.Equal(classes.approved, tt.approved) {
				t.Fatalf("requests = %v, approved = %v, want no requests and approved %v", classes.requests, classes.approved, tt.approved)
			}
		})
	}
}

func TestJoinRequestsRejected(t *testing.T) {
	tests := map[string]struct {
		class  string
		child  string
		userID int64
		err    error
		status int
	}{
		"member who is not the treasurer": {"1", "20", piotr.ID, nil, http.StatusForbidden},
		"other user's class":              {"1", "20", marek.ID, nil, http.StatusNotFound},
		"missing class":                   {"99", "20", anna.ID, nil, http.StatusNotFound},
		"missing request":                 {"1", "21", anna.ID, nil, http.StatusNotFound},
		"child id not a number":           {"1", "abc", anna.ID, nil, http.StatusNotFound},
		"store fails":                     {"1", "20", anna.ID, errors.New("db down"), http.StatusInternalServerError},
		"unauthorized":                    {"1", "20", 0, nil, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := classWithJoinRequest()
			classes.members = map[int64]bool{piotr.ID: true}
			classes.requestsErr = tt.err
			path := classesPath + "/" + tt.class + "/join-requests"

			decode[map[string]any](t, serve(t, classes, http.MethodPost, path+"/"+tt.child+"/approve", "", tt.userID), tt.status)
			decode[map[string]any](t, serve(t, classes, http.MethodDelete, path+"/"+tt.child, "", tt.userID), tt.status)
			if tt.child == "20" {
				decode[map[string]any](t, serve(t, classes, http.MethodGet, path, "", tt.userID), tt.status)
			}
			if len(classes.requests) != 1 {
				t.Fatal("join request was decided")
			}
		})
	}
}

func classWithZosia() *fakeClasses {
	classes := newClasses()
	classes.add("3B", piotr)
	classes.members = map[int64]bool{anna.ID: true, marek.ID: true}
	classes.children = []model.ClassMembership{{
		ClassID: 1, ChildID: zosiaID, JoinedAt: &generatedAt,
		Child: model.Child{ID: zosiaID, FirstName: "Zosia", LastName: "Kowalska", BirthDate: time.Date(2018, 3, 14, 0, 0, 0, 0, time.UTC), Parents: []model.User{anna}},
	}}
	return classes
}

func TestListClassChildren(t *testing.T) {
	got := decode[[]map[string]any](t, serve(t, classWithZosia(), http.MethodGet, classesPath+"/1/children", "", marek.ID), http.StatusOK)

	assertJSON(t, got, []map[string]any{{
		"id": 10.0, "firstName": "Zosia", "lastName": "Kowalska", "avatarUrl": nil, "birthDate": "2018-03-14", "joinedAt": "2026-09-03T10:15:00Z",
		"parents": []any{map[string]any{
			"id": 1.0, "firstName": "Anna", "lastName": "Kowalska", "avatarUrl": testStorageURL + "avatars/" + annaAvatar, "email": "anna@example.com",
		}},
	}})
}

func TestListClassChildrenRejected(t *testing.T) {
	classes := classWithZosia()
	classes.members = nil
	decode[map[string]any](t, serve(t, classes, http.MethodGet, classesPath+"/1/children", "", marek.ID), http.StatusNotFound)

	classes.childrenErr = errors.New("db down")
	decode[map[string]any](t, serve(t, classes, http.MethodGet, classesPath+"/1/children", "", piotr.ID), http.StatusInternalServerError)
}

func TestRemoveChild(t *testing.T) {
	for name, userID := range map[string]int64{"treasurer": piotr.ID, "parent of the child": anna.ID} {
		t.Run(name, func(t *testing.T) {
			classes := classWithZosia()

			rec := serve(t, classes, http.MethodDelete, classesPath+"/1/children/10", "", userID)
			if rec.Code != http.StatusNoContent || len(classes.children) != 0 {
				t.Fatalf("status = %d, children left = %d, want 204 and none (body %q)", rec.Code, len(classes.children), rec.Body.String())
			}
		})
	}
}

func TestRemoveChildRejected(t *testing.T) {
	tests := map[string]struct {
		path   string
		userID int64
		err    error
		status int
	}{
		"other parent of the class":  {"/1/children/10", marek.ID, nil, http.StatusForbidden},
		"user outside the class":     {"/1/children/10", 4, nil, http.StatusNotFound},
		"own child in another class": {"/99/children/10", anna.ID, nil, http.StatusNotFound},
		"missing child":              {"/1/children/11", piotr.ID, nil, http.StatusNotFound},
		"class id not a number":      {"/abc/children/10", anna.ID, nil, http.StatusNotFound},
		"child id not a number":      {"/1/children/abc", piotr.ID, nil, http.StatusNotFound},
		"payments are paid out":      {"/1/children/10", anna.ID, ledger.ErrInsufficientFunds, http.StatusUnprocessableEntity},
		"store fails":                {"/1/children/10", anna.ID, errors.New("db down"), http.StatusInternalServerError},
		"unauthorized":               {"/1/children/10", 0, nil, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			classes := classWithZosia()
			classes.childrenErr = tt.err

			decode[map[string]any](t, serve(t, classes, http.MethodDelete, classesPath+tt.path, "", tt.userID), tt.status)
			if len(classes.children) != 1 {
				t.Fatal("child was removed")
			}
		})
	}
}
