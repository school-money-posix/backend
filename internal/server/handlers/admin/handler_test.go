package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminrepo "school-money-posix/backend/internal/database/admin"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/storage"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const adminID = int64(1)

var registered = time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)

type fakeAdmin struct {
	adminStore
	list     *adminrepo.UserList
	details  *adminrepo.UserDetails
	gotID    int64
	err      error
	params   adminrepo.ListUsersParams
	blocked  []int64
	unblock  []int64
	reason   string
	actingAs int64
}

func (f *fakeAdmin) ListUsers(_ context.Context, params adminrepo.ListUsersParams) (*adminrepo.UserList, error) {
	f.params = params
	return f.list, f.err
}

func (f *fakeAdmin) GetUser(_ context.Context, id int64) (*adminrepo.UserDetails, error) {
	f.gotID = id
	return f.details, f.err
}

func (f *fakeAdmin) BlockUser(_ context.Context, userID, adminID int64, reason string) (*model.UserBlock, error) {
	f.blocked, f.reason, f.actingAs = append(f.blocked, userID), reason, adminID
	return &model.UserBlock{}, f.err
}

func (f *fakeAdmin) UnblockUser(_ context.Context, userID, adminID int64, reason string) (*model.UserBlock, error) {
	f.unblock, f.reason, f.actingAs = append(f.unblock, userID), reason, adminID
	return &model.UserBlock{}, f.err
}

type fakeStore struct {
	storage.Storage
}

func (fakeStore) PublicURL(bucket, key string) string { return "https://storage.test/" + bucket + "/" + key }

func serve(t *testing.T, store *fakeAdmin, role model.Role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(store, fakeStore{}).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		token, err := jwt.Generate(adminID, role)
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		req.AddCookie(&http.Cookie{Name: cookies.AccessToken, Value: token})
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestOnlyAdminsUseTheAdminEndpoints(t *testing.T) {
	for _, tt := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/admin/users", ""},
		{http.MethodGet, "/admin/users/2", ""},
		{http.MethodPost, "/admin/users/2/block", `{"reason":"Spam"}`},
		{http.MethodPost, "/admin/users/2/unblock", `{"reason":"Fine"}`},
	} {
		store := &fakeAdmin{list: &adminrepo.UserList{}, details: &adminrepo.UserDetails{}}
		if rec := serve(t, store, model.RoleUser, tt.method, tt.path, tt.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as user: status = %d, want 403", tt.method, tt.path, rec.Code)
		}
		if rec := serve(t, store, "", tt.method, tt.path, tt.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without login: status = %d, want 401", tt.method, tt.path, rec.Code)
		}
		if len(store.blocked)+len(store.unblock) != 0 {
			t.Errorf("%s %s changed a block for a non-admin", tt.method, tt.path)
		}
	}
}

func TestListUsersResponse(t *testing.T) {
	avatarID := "avatar-1"
	store := &fakeAdmin{list: &adminrepo.UserList{
		Total: 143,
		Items: []adminrepo.UserListItem{
			{User: model.User{ID: 2, FirstName: "Anna", LastName: "Kowalska", Email: "anna@example.com", AvatarID: &avatarID, CreatedAt: registered}, IsTreasurer: true, Classes: []string{"3B"}},
			{User: model.User{ID: 3, FirstName: "Tomasz", LastName: "Lewandowski", Email: "tomasz@example.com", CreatedAt: registered}, Classes: []string{"1A", "3B"},
				Block: &model.UserBlock{BlockedAt: registered.Add(time.Hour), Reason: "Missing invoices"}},
			{User: model.User{ID: 4, FirstName: "Marta", LastName: "Nowak", Email: "marta@example.com", CreatedAt: registered}, Classes: []string{}},
		},
	}}

	rec := serve(t, store, model.RoleAdmin, http.MethodGet, "/admin/users", "")

	want := `{"items":[` +
		`{"id":2,"firstName":"Anna","lastName":"Kowalska","email":"anna@example.com","avatarUrl":"https://storage.test/avatars/avatar-1","role":"treasurer","classes":["3B"],"registeredAt":"2026-09-01T10:00:00Z","status":"active","block":null},` +
		`{"id":3,"firstName":"Tomasz","lastName":"Lewandowski","email":"tomasz@example.com","avatarUrl":null,"role":"parent","classes":["1A","3B"],"registeredAt":"2026-09-01T10:00:00Z","status":"blocked","block":{"blockedAt":"2026-09-01T11:00:00Z","reason":"Missing invoices"}},` +
		`{"id":4,"firstName":"Marta","lastName":"Nowak","email":"marta@example.com","avatarUrl":null,"role":"parent","classes":[],"registeredAt":"2026-09-01T10:00:00Z","status":"active","block":null}` +
		`],"total":143}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("status = %d body =\n%s\nwant\n%s", rec.Code, rec.Body.String(), want)
	}
}

func TestListUsersPassesTheQuery(t *testing.T) {
	store := &fakeAdmin{list: &adminrepo.UserList{}}

	rec := serve(t, store, model.RoleAdmin, http.MethodGet, "/admin/users?search=kowal&status=blocked&limit=5&offset=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if want := (adminrepo.ListUsersParams{Search: "kowal", Status: adminrepo.StatusBlocked, Limit: 5, Offset: 10}); store.params != want {
		t.Fatalf("params = %+v, want %+v", store.params, want)
	}

	serve(t, store, model.RoleAdmin, http.MethodGet, "/admin/users", "")
	if want := (adminrepo.ListUsersParams{Limit: 20}); store.params != want {
		t.Fatalf("default params = %+v, want %+v", store.params, want)
	}
}

func TestListUsersEmptyPage(t *testing.T) {
	rec := serve(t, &fakeAdmin{list: &adminrepo.UserList{}}, model.RoleAdmin, http.MethodGet, "/admin/users", "")

	if rec.Body.String() != `{"items":[],"total":0}` {
		t.Fatalf("body = %s, want an empty items array", rec.Body.String())
	}
}

func TestListUsersRejectsBadQuery(t *testing.T) {
	for _, query := range []string{"limit=0", "limit=101", "offset=-1", "status=deleted", "search=" + strings.Repeat("a", 101)} {
		if rec := serve(t, &fakeAdmin{list: &adminrepo.UserList{}}, model.RoleAdmin, http.MethodGet, "/admin/users?"+query, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("?%s status = %d, want 400", query[:min(len(query), 20)], rec.Code)
		}
	}
}

func TestBlockAndUnblockUser(t *testing.T) {
	store := &fakeAdmin{}

	rec := serve(t, store, model.RoleAdmin, http.MethodPost, "/admin/users/2/block", `{"reason":"  Missing invoices  "}`)
	if rec.Code != http.StatusNoContent || len(store.blocked) != 1 || store.blocked[0] != 2 || store.reason != "Missing invoices" || store.actingAs != adminID {
		t.Fatalf("block: status = %d store = %+v, want 204 and user 2 blocked by admin %d with a trimmed reason", rec.Code, store, adminID)
	}

	rec = serve(t, store, model.RoleAdmin, http.MethodPost, "/admin/users/2/unblock", `{"reason":"Invoices added"}`)
	if rec.Code != http.StatusNoContent || len(store.unblock) != 1 || store.unblock[0] != 2 || store.reason != "Invoices added" {
		t.Fatalf("unblock: status = %d store = %+v, want 204 and user 2 unblocked", rec.Code, store)
	}
}

func TestBlockRejectsBadRequests(t *testing.T) {
	for _, tt := range []struct {
		name, path, body string
	}{
		{"missing reason", "/admin/users/2/block", `{}`},
		{"blank reason", "/admin/users/2/block", `{"reason":"   "}`},
		{"too long reason", "/admin/users/2/block", `{"reason":"` + strings.Repeat("a", 1001) + `"}`},
		{"not json", "/admin/users/2/block", `reason`},
		{"bad id", "/admin/users/abc/block", `{"reason":"Spam"}`},
		{"zero id", "/admin/users/0/block", `{"reason":"Spam"}`},
		{"unblock without reason", "/admin/users/2/unblock", `{}`},
	} {
		store := &fakeAdmin{}
		if rec := serve(t, store, model.RoleAdmin, http.MethodPost, tt.path, tt.body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", tt.name, rec.Code)
		}
		if len(store.blocked)+len(store.unblock) != 0 {
			t.Errorf("%s: a block was changed", tt.name)
		}
	}
}

func TestBlockErrors(t *testing.T) {
	for _, tt := range []struct {
		name     string
		path     string
		err      error
		wantCode int
	}{
		{"missing user", "block", gorm.ErrRecordNotFound, http.StatusNotFound},
		{"admin", "block", adminrepo.ErrUserIsAdmin, http.StatusForbidden},
		{"already blocked", "block", adminrepo.ErrAlreadyBlocked, http.StatusConflict},
		{"not blocked", "unblock", adminrepo.ErrNotBlocked, http.StatusConflict},
		{"missing user on unblock", "unblock", gorm.ErrRecordNotFound, http.StatusNotFound},
		{"database error", "block", errors.New("db down"), http.StatusInternalServerError},
	} {
		rec := serve(t, &fakeAdmin{err: tt.err}, model.RoleAdmin, http.MethodPost, "/admin/users/2/"+tt.path, `{"reason":"Spam"}`)
		if rec.Code != tt.wantCode {
			t.Errorf("%s: status = %d, want %d (body %q)", tt.name, rec.Code, tt.wantCode, rec.Body.String())
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
			t.Errorf("%s: body = %q, want an error message", tt.name, rec.Body.String())
		}
	}
}

func TestGetUserResponse(t *testing.T) {
	avatarID, childAvatar := "avatar-1", "child-1"
	reason := "Invoices added"
	unblocked := registered.Add(48 * time.Hour)
	store := &fakeAdmin{details: &adminrepo.UserDetails{
		User:        model.User{ID: 2, FirstName: "Anna", LastName: "Kowalska", Email: "anna@example.com", AvatarID: &avatarID, CreatedAt: registered},
		IsTreasurer: true,
		Classes:     []adminrepo.UserClass{{ID: 5, Name: "1A", School: "SP 12", IsTreasurer: false}, {ID: 6, Name: "3B", School: "SP 12", IsTreasurer: true}},
		Children: []model.Child{
			{ID: 10, FirstName: "Zosia", LastName: "Kowalska", AvatarID: &childAvatar, Membership: &model.ClassMembership{ClassID: 5, Class: model.Class{Name: "1A"}, JoinedAt: &registered}},
			{ID: 11, FirstName: "Olek", LastName: "Kowalski", Membership: &model.ClassMembership{ClassID: 6, Class: model.Class{Name: "3B"}}},
			{ID: 12, FirstName: "Jan", LastName: "Kowalski"},
		},
		Blocks: []model.UserBlock{
			{ID: 2, Reason: "Again", BlockedAt: registered.Add(72 * time.Hour), BlockedByID: 9, BlockedBy: model.User{FirstName: "Second", LastName: "Admin"}},
			{ID: 1, Reason: "Missing invoices", BlockedAt: registered.Add(24 * time.Hour), BlockedByID: 1, BlockedBy: model.User{FirstName: "Ada", LastName: "Admin"},
				UnblockReason: &reason, UnblockedAt: &unblocked, UnblockedByID: ptr(int64(9)), UnblockedBy: &model.User{ID: 9, FirstName: "Second", LastName: "Admin"}},
		},
	}}

	rec := serve(t, store, model.RoleAdmin, http.MethodGet, "/admin/users/2", "")

	want := `{"id":2,"firstName":"Anna","lastName":"Kowalska","email":"anna@example.com","avatarUrl":"https://storage.test/avatars/avatar-1","role":"treasurer",` +
		`"registeredAt":"2026-09-01T10:00:00Z","status":"blocked","block":{"blockedAt":"2026-09-04T10:00:00Z","reason":"Again"},` +
		`"classes":[{"id":5,"name":"1A","school":"SP 12","isTreasurer":false},{"id":6,"name":"3B","school":"SP 12","isTreasurer":true}],` +
		`"children":[` +
		`{"id":10,"firstName":"Zosia","lastName":"Kowalska","avatarUrl":"https://storage.test/avatars/child-1","class":{"id":5,"name":"1A","status":"active"}},` +
		`{"id":11,"firstName":"Olek","lastName":"Kowalski","avatarUrl":null,"class":{"id":6,"name":"3B","status":"pending"}},` +
		`{"id":12,"firstName":"Jan","lastName":"Kowalski","avatarUrl":null,"class":null}],` +
		`"blocks":[` +
		`{"id":2,"reason":"Again","blockedAt":"2026-09-04T10:00:00Z","blockedBy":{"id":9,"firstName":"Second","lastName":"Admin"},"unblockReason":null,"unblockedAt":null,"unblockedBy":null},` +
		`{"id":1,"reason":"Missing invoices","blockedAt":"2026-09-02T10:00:00Z","blockedBy":{"id":1,"firstName":"Ada","lastName":"Admin"},"unblockReason":"Invoices added","unblockedAt":"2026-09-03T10:00:00Z","unblockedBy":{"id":9,"firstName":"Second","lastName":"Admin"}}]}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("status = %d body =\n%s\nwant\n%s", rec.Code, rec.Body.String(), want)
	}
	if store.gotID != 2 {
		t.Fatalf("GetUser id = %d, want 2", store.gotID)
	}
}

func TestGetUserWithoutBlocksIsActive(t *testing.T) {
	store := &fakeAdmin{details: &adminrepo.UserDetails{User: model.User{ID: 3, FirstName: "Marta", LastName: "Nowak", Email: "marta@example.com", CreatedAt: registered}}}

	rec := serve(t, store, model.RoleAdmin, http.MethodGet, "/admin/users/3", "")

	want := `{"id":3,"firstName":"Marta","lastName":"Nowak","email":"marta@example.com","avatarUrl":null,"role":"parent","registeredAt":"2026-09-01T10:00:00Z","status":"active","block":null,"classes":[],"children":[],"blocks":[]}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("status = %d body =\n%s\nwant\n%s", rec.Code, rec.Body.String(), want)
	}
}

func TestGetUserOfLiftedBlockIsActive(t *testing.T) {
	unblocked := registered.Add(time.Hour)
	store := &fakeAdmin{details: &adminrepo.UserDetails{
		User:   model.User{ID: 3, CreatedAt: registered},
		Blocks: []model.UserBlock{{ID: 1, BlockedAt: registered, UnblockedAt: &unblocked, BlockedBy: model.User{}}},
	}}

	rec := serve(t, store, model.RoleAdmin, http.MethodGet, "/admin/users/3", "")

	var got UserDetailsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Status != StatusActive || got.Block != nil || len(got.Blocks) != 1 {
		t.Fatalf("status = %q block = %+v blocks = %d (%v), want an active user with the history kept", got.Status, got.Block, len(got.Blocks), err)
	}
}

func TestGetUserErrors(t *testing.T) {
	for _, tt := range []struct {
		name     string
		path     string
		err      error
		wantCode int
	}{
		{"missing user", "/admin/users/2", gorm.ErrRecordNotFound, http.StatusNotFound},
		{"bad id", "/admin/users/abc", nil, http.StatusBadRequest},
		{"zero id", "/admin/users/0", nil, http.StatusBadRequest},
		{"database error", "/admin/users/2", errors.New("db down"), http.StatusInternalServerError},
	} {
		rec := serve(t, &fakeAdmin{err: tt.err}, model.RoleAdmin, http.MethodGet, tt.path, "")
		if rec.Code != tt.wantCode {
			t.Errorf("%s: status = %d, want %d (body %q)", tt.name, rec.Code, tt.wantCode, rec.Body.String())
		}
	}
}

func ptr[T any](v T) *T { return &v }
