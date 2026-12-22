package fundraisers

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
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
	fundraisersPath = "/fundraisers"
	testStorageURL  = "https://storage.test/"
	testIBAN        = "PL27999000001234567890123456"
	annaID          = int64(1)
	piotrID         = int64(2)
	marekID         = int64(3)
	validBody       = `{"goal":"Theatre trip","description":"Tickets and the bus","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":4500}`
	annaStaged      = "uploads/fundraiser-logos/1"
	paymentsPath    = fundraisersPath + "/1/payments"
	validPayment    = `{"childId":11,"amount":5000}`
)

var (
	annaAvatar = "anna-avatar"
	anna       = model.User{ID: annaID, FirstName: "Anna", LastName: "Kowalska", AvatarID: &annaAvatar}
	piotr      = model.User{ID: piotrID, FirstName: "Piotr", LastName: "Nowak"}
	ola        = model.Child{ID: 11, FirstName: "Ola", LastName: "Nowak"}
	class3B    = model.Class{ID: 1, Name: "3B", School: "SP 12", TreasurerID: annaID}
	startDate  = time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	endDate    = time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	paidAt     = time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC)
)

type fakeFundraisers struct {
	err         error
	updateErr   error
	payErr      error
	children    []fundraiser.Child
	payment     *fundraiser.PayResult
	paid        []fundraiser.PayParams
	payments    []fundraiser.Payment
	fundraisers map[int64]*model.Fundraiser
	nextID      int64
}

func newFundraisers() *fakeFundraisers {
	return &fakeFundraisers{fundraisers: map[int64]*model.Fundraiser{}}
}

func (f *fakeFundraisers) Create(_ context.Context, fr model.Fundraiser) (*model.Fundraiser, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.nextID++
	fr.ID = f.nextID
	fr.Class = class3B
	fr.Account = model.Account{ID: 100 + fr.ID, IBAN: testIBAN}
	fr.AccountID = fr.Account.ID
	f.fundraisers[fr.ID] = &fr
	cp := fr
	return &cp, nil
}

func (f *fakeFundraisers) add() *model.Fundraiser {
	created, _ := f.Create(context.Background(), model.Fundraiser{
		ClassID:        class3B.ID,
		Goal:           "Theatre trip",
		Description:    "Tickets and the bus",
		StartDate:      startDate,
		EndDate:        endDate,
		AmountPerChild: 4500,
	})
	return f.fundraisers[created.ID]
}

func (f *fakeFundraisers) ListForUser(_ context.Context, userID int64) ([]model.Fundraiser, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []model.Fundraiser
	for id := f.nextID; id >= 1; id-- {
		if fr, ok := f.fundraisers[id]; ok && userID != marekID {
			out = append(out, *fr)
		}
	}
	return out, nil
}

func (f *fakeFundraisers) GetForUser(_ context.Context, id, userID int64) (*model.Fundraiser, error) {
	if f.err != nil {
		return nil, f.err
	}
	fr, ok := f.fundraisers[id]
	if !ok || userID == marekID {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *fr
	return &cp, nil
}

func (f *fakeFundraisers) Update(_ context.Context, id int64, details model.Fundraiser) (*model.Fundraiser, error) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	fr, ok := f.fundraisers[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	fr.Goal, fr.Description, fr.AmountPerChild = details.Goal, details.Description, details.AmountPerChild
	fr.StartDate, fr.EndDate = details.StartDate, details.EndDate
	cp := *fr
	return &cp, nil
}

func (f *fakeFundraisers) ListChildren(_ context.Context, id int64) ([]fundraiser.Child, error) {
	return f.children, f.err
}

func (f *fakeFundraisers) SetLogoID(_ context.Context, id int64, logoID *string) (*string, error) {
	fr, ok := f.fundraisers[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	old := fr.LogoID
	fr.LogoID = logoID
	return old, nil
}

func (f *fakeFundraisers) Pay(_ context.Context, params fundraiser.PayParams) (*fundraiser.PayResult, error) {
	if f.payErr != nil {
		return nil, f.payErr
	}
	f.paid = append(f.paid, params)
	return f.payment, nil
}

func (f *fakeFundraisers) ListPayments(_ context.Context, id int64) ([]fundraiser.Payment, error) {
	return f.payments, f.err
}

type fakeClasses struct{}

func (fakeClasses) GetForUser(_ context.Context, id, userID int64) (*model.Class, error) {
	if id != class3B.ID || userID == marekID {
		return nil, gorm.ErrRecordNotFound
	}
	c := class3B
	return &c, nil
}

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

func serve(t *testing.T, fundraisers *fakeFundraisers, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	return serveWith(t, fundraisers, &fakeStore{}, method, path, body, userID)
}

func serveWith(t *testing.T, fundraisers *fakeFundraisers, store *fakeStore, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	NewHandler(fundraisers, fakeClasses{}, store).RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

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

func theatreTrip(id float64, isTreasurer bool) map[string]any {
	return map[string]any{
		"id": id, "class": map[string]any{"id": 1.0, "name": "3B"},
		"goal": "Theatre trip", "description": "Tickets and the bus", "logoUrl": nil,
		"startDate": "2027-01-10", "endDate": "2027-01-31", "amountPerChild": 4500.0,
		"childrenCount": 0.0, "targetAmount": 0.0, "collectedAmount": 0.0,
		"iban": testIBAN, "balance": 0.0, "isTreasurer": isTreasurer,
	}
}

func TestCreateFundraiser(t *testing.T) {
	fundraisers := newFundraisers()
	body := `{"classId":1,"goal":"  Theatre trip ","description":"Tickets and the bus","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":4500}`
	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, fundraisersPath, body, annaID), http.StatusCreated)

	assertJSON(t, got, theatreTrip(1, true))
	stored := fundraisers.fundraisers[1]
	if stored == nil || stored.ClassID != class3B.ID || !stored.StartDate.Equal(startDate) || !stored.EndDate.Equal(endDate) {
		t.Fatalf("stored fundraiser = %+v, want one of Class %d from %v to %v", stored, class3B.ID, startDate, endDate)
	}
}

func TestCreateFundraiserOnOneDay(t *testing.T) {
	body := `{"classId":1,"goal":"Cinema","description":"Popcorn","startDate":"2027-01-10","endDate":"2027-01-10","amountPerChild":1}`
	decode[map[string]any](t, serve(t, newFundraisers(), http.MethodPost, fundraisersPath, body, annaID), http.StatusCreated)
}

func TestCreateFundraiserRejected(t *testing.T) {
	withClass := func(fields string) string { return `{"classId":1,` + fields + `}` }
	tests := map[string]struct {
		body   string
		userID int64
		status int
	}{
		"missing class":        {validBody, annaID, http.StatusBadRequest},
		"missing goal":         {withClass(`"description":"Tickets","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"blank goal":           {withClass(`"goal":"  ","description":"Tickets","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"blank description":    {withClass(`"goal":"Trip","description":" ","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"too long goal":        {withClass(`"goal":"` + strings.Repeat("a", 101) + `","description":"Tickets","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"invalid start date":   {withClass(`"goal":"Trip","description":"Tickets","startDate":"10.01.2027","endDate":"2027-01-31","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"invalid end date":     {withClass(`"goal":"Trip","description":"Tickets","startDate":"2027-01-10","endDate":"2027-02-30","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"end before start":     {withClass(`"goal":"Trip","description":"Tickets","startDate":"2027-01-31","endDate":"2027-01-10","amountPerChild":4500`), annaID, http.StatusBadRequest},
		"zero amount":          {withClass(`"goal":"Trip","description":"Tickets","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":0`), annaID, http.StatusBadRequest},
		"negative amount":      {withClass(`"goal":"Trip","description":"Tickets","startDate":"2027-01-10","endDate":"2027-01-31","amountPerChild":-100`), annaID, http.StatusBadRequest},
		"parent of the class":  {withClass(validBody[1 : len(validBody)-1]), piotrID, http.StatusForbidden},
		"not a member":         {withClass(validBody[1 : len(validBody)-1]), marekID, http.StatusNotFound},
		"missing class record": {`{"classId":99,` + validBody[1:], annaID, http.StatusNotFound},
		"unauthorized":         {withClass(validBody[1 : len(validBody)-1]), 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, fundraisersPath, tt.body, tt.userID), tt.status)

			if len(fundraisers.fundraisers) != 0 {
				t.Fatalf("fundraisers = %v, want none created", fundraisers.fundraisers)
			}
		})
	}
}

func TestListFundraisers(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	fundraisers.add()

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, fundraisersPath, "", piotrID), http.StatusOK)
	assertJSON(t, got, []map[string]any{theatreTrip(2, false), theatreTrip(1, false)})

	got = decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, fundraisersPath, "", marekID), http.StatusOK)
	if len(got) != 0 {
		t.Fatalf("fundraisers of a stranger = %v, want an empty list", got)
	}
}

func TestGetFundraiserWithPaymentsOfChildren(t *testing.T) {
	fundraisers := newFundraisers()
	logo, zuzaAvatar := "logo", "zuza-avatar"
	fr := fundraisers.add()
	fr.LogoID, fr.ChildrenCount, fr.CollectedAmount, fr.Account.Balance = &logo, 3, 8000, 6000
	fundraisers.children = []fundraiser.Child{
		{Child: model.Child{ID: 11, FirstName: "Ola", LastName: "Kowalska"}, PaidAmount: 3500},
		{Child: model.Child{ID: 12, FirstName: "Jan", LastName: "Nowak"}, PaidAmount: 0},
		{Child: model.Child{ID: 13, FirstName: "Zuza", LastName: "Wójcik", AvatarID: &zuzaAvatar}, PaidAmount: 4500},
	}

	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, fundraisersPath+"/1", "", piotrID), http.StatusOK)

	want := theatreTrip(1, false)
	want["logoUrl"] = testStorageURL + "avatars/logo"
	want["childrenCount"], want["targetAmount"], want["collectedAmount"], want["balance"] = 3.0, 13500.0, 8000.0, 6000.0
	want["children"] = []any{
		map[string]any{"id": 11.0, "firstName": "Ola", "lastName": "Kowalska", "avatarUrl": nil, "paidAmount": 3500.0, "status": "partial"},
		map[string]any{"id": 12.0, "firstName": "Jan", "lastName": "Nowak", "avatarUrl": nil, "paidAmount": 0.0, "status": "unpaid"},
		map[string]any{"id": 13.0, "firstName": "Zuza", "lastName": "Wójcik", "avatarUrl": testStorageURL + "avatars/" + zuzaAvatar, "paidAmount": 4500.0, "status": "paid"},
	}
	assertJSON(t, got, want)
}

func TestGetFundraiserWithoutChildren(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()

	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, fundraisersPath+"/1", "", annaID), http.StatusOK)
	if children, ok := got["children"].([]any); !ok || len(children) != 0 || got["isTreasurer"] != true {
		t.Fatalf("fundraiser = %v, want an empty children list for the treasurer", got)
	}
}

func TestGetFundraiserNotFound(t *testing.T) {
	tests := map[string]struct {
		path   string
		userID int64
		status int
	}{
		"not a member":       {fundraisersPath + "/1", marekID, http.StatusNotFound},
		"missing fundraiser": {fundraisersPath + "/99", annaID, http.StatusNotFound},
		"invalid id":         {fundraisersPath + "/abc", annaID, http.StatusNotFound},
		"unauthorized":       {fundraisersPath + "/1", 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add()
			decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, tt.path, "", tt.userID), tt.status)
		})
	}
}

func TestUpdateFundraiser(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	body := `{"goal":"Cinema","description":"Popcorn included","startDate":"2027-02-01","endDate":"2027-02-14","amountPerChild":3000}`

	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPut, fundraisersPath+"/1", body, annaID), http.StatusOK)

	want := theatreTrip(1, true)
	want["goal"], want["description"], want["startDate"], want["endDate"], want["amountPerChild"] = "Cinema", "Popcorn included", "2027-02-01", "2027-02-14", 3000.0
	assertJSON(t, got, want)
}

func TestUpdateFundraiserRejected(t *testing.T) {
	tests := map[string]struct {
		path      string
		body      string
		userID    int64
		updateErr error
		status    int
	}{
		"invalid body":        {fundraisersPath + "/1", `{"goal":"Cinema"}`, annaID, nil, http.StatusBadRequest},
		"end before start":    {fundraisersPath + "/1", strings.Replace(validBody, "2027-01-31", "2027-01-01", 1), annaID, nil, http.StatusBadRequest},
		"deleted meanwhile":   {fundraisersPath + "/1", validBody, annaID, gorm.ErrRecordNotFound, http.StatusNotFound},
		"parent of the class": {fundraisersPath + "/1", validBody, piotrID, nil, http.StatusForbidden},
		"not a member":        {fundraisersPath + "/1", validBody, marekID, nil, http.StatusNotFound},
		"missing fundraiser":  {fundraisersPath + "/99", validBody, annaID, nil, http.StatusNotFound},
		"unauthorized":        {fundraisersPath + "/1", validBody, 0, nil, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fr := fundraisers.add()
			fr.Goal = "Old goal"
			fundraisers.updateErr = tt.updateErr
			decode[map[string]any](t, serve(t, fundraisers, http.MethodPut, tt.path, tt.body, tt.userID), tt.status)

			if fr.Goal != "Old goal" {
				t.Fatalf("goal = %q, want the fundraiser unchanged", fr.Goal)
			}
		})
	}
}

func TestFundraisersInternalError(t *testing.T) {
	tests := map[string]struct {
		method string
		path   string
		body   string
	}{
		"create":        {http.MethodPost, fundraisersPath, `{"classId":1,` + validBody[1:]},
		"list":          {http.MethodGet, fundraisersPath, ""},
		"get":           {http.MethodGet, fundraisersPath + "/1", ""},
		"update":        {http.MethodPut, fundraisersPath + "/1", validBody},
		"pay":           {http.MethodPost, paymentsPath, validPayment},
		"list payments": {http.MethodGet, paymentsPath, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add()
			fundraisers.err = errors.New("database is down")
			got := decode[map[string]any](t, serve(t, fundraisers, tt.method, tt.path, tt.body, annaID), http.StatusInternalServerError)

			if got["error"] != "internal server error" {
				t.Fatalf("error = %v, want %q", got["error"], "internal server error")
			}
		})
	}
}

func TestRequestFundraiserLogoUpload(t *testing.T) {
	store := &fakeStore{}
	body := `{"contentType":"image/png","size":2048}`
	got := decode[map[string]any](t, serveWith(t, logoFixture(), store, http.MethodPost, fundraisersPath+"/1/logo/upload-url", body, annaID), http.StatusOK)

	if store.presigned != annaStaged {
		t.Fatalf("presigned %q, want %q", store.presigned, annaStaged)
	}
	if want := testStorageURL + "upload/" + annaStaged; got["uploadUrl"] != want {
		t.Fatalf("uploadUrl = %v, want %q", got["uploadUrl"], want)
	}
}

func TestConfirmFundraiserLogoUpload(t *testing.T) {
	fundraisers := logoFixture()
	store := &fakeStore{objects: map[string]bool{annaStaged: true, "avatars/old": true}}
	rec := serveWith(t, fundraisers, store, http.MethodPost, fundraisersPath+"/1/logo/uploaded", "", annaID)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}

	newID := fundraisers.fundraisers[1].LogoID
	if newID == nil || *newID == "old" {
		t.Fatal("logo id was not replaced")
	}
	if want := map[string]bool{"avatars/" + *newID: true}; !maps.Equal(store.objects, want) {
		t.Fatalf("objects = %v, want %v", store.objects, want)
	}
	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, fundraisersPath+"/1", "", piotrID), http.StatusOK)
	if want := testStorageURL + "avatars/" + *newID; got["logoUrl"] != want {
		t.Fatalf("logoUrl = %v, want %q", got["logoUrl"], want)
	}
}

func TestDeleteFundraiserLogo(t *testing.T) {
	fundraisers := logoFixture()
	store := &fakeStore{objects: map[string]bool{"avatars/old": true}}
	rec := serveWith(t, fundraisers, store, http.MethodDelete, fundraisersPath+"/1/logo", "", annaID)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}

	if got := fundraisers.fundraisers[1].LogoID; got != nil {
		t.Fatalf("logo id = %q, want nil", *got)
	}
	if len(store.objects) != 0 {
		t.Fatalf("objects = %v, want the old logo deleted", store.objects)
	}
}

func TestFundraiserLogoRejected(t *testing.T) {
	logoPaths := []string{"/logo/upload-url", "/logo/uploaded", "/logo"}
	tests := map[string]struct {
		id     string
		userID int64
		status int
	}{
		"parent of the class": {"1", piotrID, http.StatusForbidden},
		"not a member":        {"1", marekID, http.StatusNotFound},
		"missing fundraiser":  {"99", annaID, http.StatusNotFound},
		"unauthorized":        {"1", 0, http.StatusUnauthorized},
	}

	for name, tt := range tests {
		for _, path := range logoPaths {
			t.Run(name+" "+path, func(t *testing.T) {
				fundraisers := logoFixture()
				store := &fakeStore{objects: map[string]bool{annaStaged: true, "avatars/old": true}}
				want := maps.Clone(store.objects)
				method := http.MethodPost
				if path == "/logo" {
					method = http.MethodDelete
				}
				decode[map[string]any](t, serveWith(t, fundraisers, store, method, fundraisersPath+"/"+tt.id+path, `{"contentType":"image/png","size":2048}`, tt.userID), tt.status)

				if got := fundraisers.fundraisers[1].LogoID; got == nil || *got != "old" {
					t.Fatalf("logo id = %v, want %q", got, "old")
				}
				if store.presigned != "" || !maps.Equal(store.objects, want) {
					t.Fatalf("presigned %q and objects %v, want storage untouched", store.presigned, store.objects)
				}
			})
		}
	}
}

func TestConfirmFundraiserLogoWithoutUpload(t *testing.T) {
	fundraisers := logoFixture()
	store := &fakeStore{objects: map[string]bool{"avatars/old": true}}
	got := decode[map[string]any](t, serveWith(t, fundraisers, store, http.MethodPost, fundraisersPath+"/1/logo/uploaded", "", annaID), http.StatusConflict)

	if got["error"] != "file is not uploaded" {
		t.Fatalf("error = %v, want %q", got["error"], "file is not uploaded")
	}
	if want := map[string]bool{"avatars/old": true}; !maps.Equal(store.objects, want) || *fundraisers.fundraisers[1].LogoID != "old" {
		t.Fatalf("objects = %v, logo = %q, want the old logo kept", store.objects, *fundraisers.fundraisers[1].LogoID)
	}
}

func logoFixture() *fakeFundraisers {
	fundraisers := newFundraisers()
	old := "old"
	fundraisers.add().LogoID = &old
	return fundraisers
}

func TestPayForChild(t *testing.T) {
	fundraisers := newFundraisers()
	fr := fundraisers.add()
	fundraisers.payment = &fundraiser.PayResult{
		Payment: fundraiser.Payment{
			FundraiserPayment: model.FundraiserPayment{ID: 31, Fundraiser: *fr, Child: ola, Amount: 3500, CreatedAt: paidAt},
			PaidBy:            piotr,
		},
		Change:     1500,
		PaidAmount: 4500,
	}

	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, paymentsPath, validPayment, piotrID), http.StatusCreated)

	want := map[string]any{
		"id":         31.0,
		"child":      map[string]any{"id": 11.0, "firstName": "Ola", "lastName": "Nowak", "avatarUrl": nil},
		"paidBy":     map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil},
		"amount":     3500.0,
		"createdAt":  "2027-01-12T09:00:00Z",
		"change":     1500.0,
		"paidAmount": 4500.0,
		"status":     "paid",
	}
	assertJSON(t, got, want)
	if len(fundraisers.paid) != 1 {
		t.Fatalf("payments made = %d, want 1", len(fundraisers.paid))
	}
	params := fundraisers.paid[0]
	if params.FundraiserID != 1 || params.ChildID != ola.ID || params.PaidByID != piotrID || params.Amount != 5000 {
		t.Fatalf("Pay params = %+v, want 5000 for Child %d by User %d", params, ola.ID, piotrID)
	}
}

func TestPayPartOfTheAmount(t *testing.T) {
	fundraisers := newFundraisers()
	fr := fundraisers.add()
	fundraisers.payment = &fundraiser.PayResult{
		Payment: fundraiser.Payment{
			FundraiserPayment: model.FundraiserPayment{ID: 31, Fundraiser: *fr, Child: ola, Amount: 1000, CreatedAt: paidAt},
			PaidBy:            anna,
		},
		PaidAmount: 1000,
	}

	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, paymentsPath, `{"childId":11,"amount":1000}`, annaID), http.StatusCreated)
	if got["status"] != "partial" || got["change"] != 0.0 || got["paidAmount"] != 1000.0 {
		t.Fatalf("payment = %v, want a partial payment of 1000 without change", got)
	}
}

func TestPayRejected(t *testing.T) {
	tests := map[string]struct {
		path    string
		body    string
		userID  int64
		payErr  error
		status  int
		message string
	}{
		"missing child":      {paymentsPath, `{"amount":5000}`, piotrID, nil, http.StatusBadRequest, ""},
		"zero amount":        {paymentsPath, `{"childId":11,"amount":0}`, piotrID, nil, http.StatusBadRequest, ""},
		"negative amount":    {paymentsPath, `{"childId":11,"amount":-500}`, piotrID, nil, http.StatusBadRequest, ""},
		"too much":           {paymentsPath, `{"childId":11,"amount":10000001}`, piotrID, nil, http.StatusBadRequest, ""},
		"child not in class": {paymentsPath, validPayment, piotrID, fundraiser.ErrChildNotInClass, http.StatusNotFound, "child not found"},
		"already paid":       {paymentsPath, validPayment, piotrID, fundraiser.ErrAlreadyPaid, http.StatusConflict, "child has already paid the whole amount"},
		"insufficient funds": {paymentsPath, validPayment, piotrID, ledger.ErrInsufficientFunds, http.StatusUnprocessableEntity, "insufficient funds"},
		"deleted meanwhile":  {paymentsPath, validPayment, piotrID, gorm.ErrRecordNotFound, http.StatusNotFound, "fundraiser not found"},
		"database down":      {paymentsPath, validPayment, piotrID, errors.New("database is down"), http.StatusInternalServerError, "internal server error"},
		"not a member":       {paymentsPath, validPayment, marekID, nil, http.StatusNotFound, "fundraiser not found"},
		"missing fundraiser": {fundraisersPath + "/99/payments", validPayment, piotrID, nil, http.StatusNotFound, "fundraiser not found"},
		"unauthorized":       {paymentsPath, validPayment, 0, nil, http.StatusUnauthorized, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add()
			fundraisers.payErr = tt.payErr
			got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, tt.path, tt.body, tt.userID), tt.status)

			if tt.message != "" && got["error"] != tt.message {
				t.Fatalf("error = %v, want %q", got["error"], tt.message)
			}
			if len(fundraisers.paid) != 0 {
				t.Fatalf("payments made = %v, want none", fundraisers.paid)
			}
		})
	}
}

func TestListPayments(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	fundraisers.payments = []fundraiser.Payment{
		{FundraiserPayment: model.FundraiserPayment{ID: 33, Child: ola, Amount: -500, CreatedAt: paidAt.Add(2 * time.Hour)}, PaidBy: piotr},
		{FundraiserPayment: model.FundraiserPayment{ID: 32, Child: ola, Amount: 1000, CreatedAt: paidAt.Add(time.Hour)}, PaidBy: anna},
		{FundraiserPayment: model.FundraiserPayment{ID: 31, Child: ola, Amount: 3500, CreatedAt: paidAt}, PaidBy: piotr},
	}

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, paymentsPath, "", piotrID), http.StatusOK)

	child := map[string]any{"id": 11.0, "firstName": "Ola", "lastName": "Nowak", "avatarUrl": nil}
	want := []map[string]any{
		{
			"id":        33.0,
			"child":     child,
			"paidBy":    map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil},
			"amount":    -500.0,
			"createdAt": "2027-01-12T11:00:00Z",
		},
		{
			"id":        32.0,
			"child":     child,
			"paidBy":    map[string]any{"id": 1.0, "firstName": "Anna", "lastName": "Kowalska", "avatarUrl": testStorageURL + "avatars/" + annaAvatar},
			"amount":    1000.0,
			"createdAt": "2027-01-12T10:00:00Z",
		},
		{
			"id":        31.0,
			"child":     child,
			"paidBy":    map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil},
			"amount":    3500.0,
			"createdAt": "2027-01-12T09:00:00Z",
		},
	}
	assertJSON(t, got, want)
}

func TestListPaymentsRejected(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, paymentsPath, "", annaID), http.StatusOK)
	if len(got) != 0 {
		t.Fatalf("payments = %v, want an empty list", got)
	}
	decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, paymentsPath, "", marekID), http.StatusNotFound)
	decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, fundraisersPath+"/99/payments", "", annaID), http.StatusNotFound)
}
