package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/database/wallet"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	annaID    = int64(1)
	accountID = int64(7)
)

var (
	createdAt = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC) // a Sunday
	monday    = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
)

type fakeWallets struct {
	err               error
	account           model.Account
	noExternalAccount bool
	deposits          []model.Transfer
	withdrawn         []model.Transfer
	page              wallet.Transactions
	limit             int
	offset            int
	direction         ledger.Direction
}

func newWallets() *fakeWallets {
	return &fakeWallets{account: model.Account{ID: accountID, IBAN: "PL27999000001234567890123456", Balance: 24500}}
}

func (f *fakeWallets) Get(context.Context, int64) (*model.Account, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &f.account, nil
}

func (f *fakeWallets) Deposit(_ context.Context, _, amount int64, title, details string) (*model.Transfer, error) {
	if f.err != nil {
		return nil, f.err
	}
	id := accountID
	t := model.Transfer{ID: int64(len(f.deposits) + 1), ToAccountID: &id, Amount: amount, Kind: model.TransferKindDeposit, Title: title, Details: details, CreatedAt: createdAt}
	f.deposits = append(f.deposits, t)
	return &t, nil
}

func (f *fakeWallets) TransferToExternalAccount(_ context.Context, _, amount int64, title string) (*model.Transfer, error) {
	if f.noExternalAccount {
		return nil, wallet.ErrNoExternalAccount
	}
	if f.err != nil {
		return nil, f.err
	}
	id := accountID
	t := model.Transfer{ID: int64(len(f.withdrawn) + 1), FromAccountID: &id, Amount: amount, Kind: model.TransferKindWithdrawal, Title: title, Details: "PL61 … 2874", CreatedAt: createdAt}
	f.withdrawn = append(f.withdrawn, t)
	return &t, nil
}

func (f *fakeWallets) ListTransactions(_ context.Context, _ int64, direction ledger.Direction, limit, offset int) (*wallet.Transactions, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.limit, f.offset, f.direction = limit, offset, direction
	return &f.page, nil
}

func TestGetWallet(t *testing.T) {
	rec := serve(t, newWallets(), http.MethodGet, "/wallet", "", annaID)
	got := decode[WalletResponse](t, rec, http.StatusOK)
	assertJSON(t, got, WalletResponse{IBAN: "PL27999000001234567890123456", Balance: 24500})
}

func TestWalletRequiresLogin(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/wallet"},
		{http.MethodPost, "/wallet/top-up"},
		{http.MethodPost, "/wallet/external-transfer"},
		{http.MethodGet, "/wallet/transactions"},
	} {
		if rec := serve(t, newWallets(), route.method, route.path, "{}", 0); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s status = %d, want 401", route.method, route.path, rec.Code)
		}
	}
}

func TestWalletUnknownUser(t *testing.T) {
	wallets := newWallets()
	wallets.err = gorm.ErrRecordNotFound
	if rec := serve(t, wallets, http.MethodGet, "/wallet", "", annaID); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestTopUp(t *testing.T) {
	wallets := newWallets()
	rec := serve(t, wallets, http.MethodPost, "/wallet/top-up", `{"amount":10000,"method":"blik"}`, annaID)
	got := decode[TransactionResponse](t, rec, http.StatusCreated)
	assertJSON(t, got, TransactionResponse{ID: 1, Kind: model.TransferKindDeposit, Direction: "in", Status: StatusCompleted, Amount: 10000, Title: "Wallet top-up", Details: ptr("BLIK"), CreatedAt: createdAt})
}

func TestTopUpRejectsInvalidRequests(t *testing.T) {
	for name, body := range map[string]string{
		"no amount":      `{"method":"blik"}`,
		"zero amount":    `{"amount":0,"method":"blik"}`,
		"negative":       `{"amount":-5,"method":"card"}`,
		"too much":       `{"amount":10000001,"method":"card"}`,
		"unknown method": `{"amount":100,"method":"cash"}`,
		"no method":      `{"amount":100}`,
		"not json":       `nope`,
	} {
		wallets := newWallets()
		if rec := serve(t, wallets, http.MethodPost, "/wallet/top-up", body, annaID); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
		if len(wallets.deposits) != 0 {
			t.Errorf("%s: money was deposited", name)
		}
	}
}

func TestExternalTransfer(t *testing.T) {
	tests := []struct {
		name, body, wantTitle string
	}{
		{"title", `{"amount":5000,"title":"  Zwrot  "}`, "Zwrot"},
		{"default title", `{"amount":5000}`, "External transfer"},
		{"blank title", `{"amount":5000,"title":"   "}`, "External transfer"},
		{"minimum amount", `{"amount":100}`, "External transfer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wallets := newWallets()
			rec := serve(t, wallets, http.MethodPost, "/wallet/external-transfer", tt.body, annaID)
			got := decode[TransactionResponse](t, rec, http.StatusCreated)
			if got.Kind != model.TransferKindWithdrawal || got.Direction != "out" || got.Title != tt.wantTitle {
				t.Fatalf("response = %+v, want an outgoing withdrawal titled %q", got, tt.wantTitle)
			}
			if got.Status != StatusPending || got.Details == nil || *got.Details != "PL61 … 2874" {
				t.Fatalf("response = %+v, want a pending transfer with the masked external IBAN", got)
			}
		})
	}
}

func TestExternalTransferRejected(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		setup    func(*fakeWallets)
		wantCode int
	}{
		{"below minimum", `{"amount":99}`, nil, http.StatusBadRequest},
		{"no amount", `{"title":"x"}`, nil, http.StatusBadRequest},
		{"title too long", `{"amount":500,"title":"` + strings.Repeat("a", 141) + `"}`, nil, http.StatusBadRequest},
		{"no external account", `{"amount":500}`, func(f *fakeWallets) { f.noExternalAccount = true }, http.StatusConflict},
		{"insufficient funds", `{"amount":500}`, func(f *fakeWallets) { f.err = ledger.ErrInsufficientFunds }, http.StatusUnprocessableEntity},
		{"unexpected error", `{"amount":500}`, func(f *fakeWallets) { f.err = errors.New("boom") }, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wallets := newWallets()
			if tt.setup != nil {
				tt.setup(wallets)
			}
			if rec := serve(t, wallets, http.MethodPost, "/wallet/external-transfer", tt.body, annaID); rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantCode, rec.Body.String())
			}
			if len(wallets.withdrawn) != 0 {
				t.Fatal("money was withdrawn")
			}
		})
	}
}

func TestListTransactions(t *testing.T) {
	other := int64(9)
	in, out := accountID, accountID
	wallets := newWallets()
	wallets.page = wallet.Transactions{AccountID: accountID, Total: 3, Items: []model.Transfer{
		{ID: 3, FromAccountID: &in, ToAccountID: &other, Amount: 300, Kind: model.TransferKindTransfer, Title: "Class trip", CreatedAt: createdAt},
		{ID: 2, FromAccountID: &out, Amount: 200, Kind: model.TransferKindWithdrawal, Title: "Wypłata", CreatedAt: createdAt},
		{ID: 1, ToAccountID: &in, Amount: 100, Kind: model.TransferKindDeposit, Title: "Wallet top-up", Details: "BLIK", CreatedAt: createdAt},
	}}

	rec := serve(t, wallets, http.MethodGet, "/wallet/transactions?limit=10&offset=5&direction=out", "", annaID)
	got := decode[TransactionsResponse](t, rec, http.StatusOK)
	assertJSON(t, got, TransactionsResponse{Total: 3, Items: []TransactionResponse{
		{ID: 3, Kind: model.TransferKindTransfer, Direction: "out", Status: StatusCompleted, Amount: 300, Title: "Class trip", CreatedAt: createdAt},
		{ID: 2, Kind: model.TransferKindWithdrawal, Direction: "out", Status: StatusPending, Amount: 200, Title: "Wypłata", CreatedAt: createdAt},
		{ID: 1, Kind: model.TransferKindDeposit, Direction: "in", Status: StatusCompleted, Amount: 100, Title: "Wallet top-up", Details: ptr("BLIK"), CreatedAt: createdAt},
	}})
	if wallets.limit != 10 || wallets.offset != 5 || wallets.direction != ledger.DirectionOut {
		t.Fatalf("limit/offset/direction = %d/%d/%q, want 10/5/out", wallets.limit, wallets.offset, wallets.direction)
	}
}

func TestListTransactionsDefaultsAndEmpty(t *testing.T) {
	wallets := newWallets()
	rec := serve(t, wallets, http.MethodGet, "/wallet/transactions", "", annaID)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("response = %d %s, want 200 with an empty items list", rec.Code, rec.Body.String())
	}
	if wallets.limit != 20 || wallets.offset != 0 || wallets.direction != ledger.DirectionAny {
		t.Fatalf("limit/offset/direction = %d/%d/%q, want 20/0/any", wallets.limit, wallets.offset, wallets.direction)
	}
}

func TestListTransactionsRejectsBadPaging(t *testing.T) {
	for _, query := range []string{"limit=0", "limit=101", "offset=-1", "limit=abc", "direction=sideways"} {
		if rec := serve(t, newWallets(), http.MethodGet, "/wallet/transactions?"+query, "", annaID); rec.Code != http.StatusBadRequest {
			t.Errorf("?%s status = %d, want 400", query, rec.Code)
		}
	}
}

func serve(t *testing.T, wallets *fakeWallets, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)

	r := gin.New()
	handler := NewHandler(wallets)
	handler.now = func() time.Time { return monday }
	handler.RegisterRoutes(r.Group("/", middleware.Auth(jwt)))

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

func TestWithdrawalIsPendingUntilTheEndOfTheNextBusinessDay(t *testing.T) {
	out := accountID
	friday := model.Transfer{ID: 1, FromAccountID: &out, Amount: 100, Kind: model.TransferKindWithdrawal, CreatedAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)}
	settled := time.Date(2026, 12, 21, 23, 0, 0, 0, time.UTC) // Tuesday 00:00 in Warsaw

	for _, tt := range []struct {
		name string
		now  time.Time
		want TransactionStatus
	}{
		{"right after ordering", friday.CreatedAt, StatusPending},
		{"over the weekend", time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), StatusPending},
		{"on Monday, the next business day", monday, StatusPending},
		{"a minute before it is booked", settled.Add(-time.Minute), StatusPending},
		{"when it is booked", settled, StatusCompleted},
	} {
		if got := newTransactionResponse(friday, accountID, tt.now).Status; got != tt.want {
			t.Errorf("%s: status = %q, want %q", tt.name, got, tt.want)
		}
	}

	in := accountID
	deposit := model.Transfer{ID: 2, ToAccountID: &in, Amount: 100, Kind: model.TransferKindDeposit, CreatedAt: friday.CreatedAt}
	if got := newTransactionResponse(deposit, accountID, friday.CreatedAt).Status; got != StatusCompleted {
		t.Errorf("deposit status = %q, want %q", got, StatusCompleted)
	}
}

func ptr[T any](v T) *T { return &v }
