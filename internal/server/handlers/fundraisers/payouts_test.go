package fundraisers

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/database/ledger"
	"school-money-posix/backend/internal/model"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

const (
	payoutsPath = fundraisersPath + "/1/payouts"
	returnsPath = fundraisersPath + "/1/returns"
	validPayout = `{"amount":3000,"title":"  Theatre deposit "}`
)

func payoutOf(id, amount int64) fundraisermodel.Payout {
	return fundraisermodel.Payout{
		ID:        id,
		Amount:    amount,
		Transfer:  model.Transfer{Title: "Theatre trip", Details: "Theatre deposit"},
		CreatedAt: paidAt,
	}
}

func payoutJSON(id, amount float64) map[string]any {
	return map[string]any{
		"id":        id,
		"amount":    amount,
		"title":     "Theatre deposit",
		"createdAt": paidAt.Format(time.RFC3339),
	}
}

func TestCreatePayoutAndReturn(t *testing.T) {
	tests := map[string]struct {
		path    string
		amount  int64
		created func(*fakeFundraisers) []fundraiser.PayoutParams
	}{
		"payout": {payoutsPath, 3000, func(fake *fakeFundraisers) []fundraiser.PayoutParams { return fake.paidOut }},
		"return": {returnsPath, -3000, func(fake *fakeFundraisers) []fundraiser.PayoutParams { return fake.returned }},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add()
			payout := payoutOf(41, test.amount)
			fundraisers.payout = &payout

			got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, test.path, validPayout, treasurerID), http.StatusCreated)

			assertJSON(t, got, payoutJSON(41, float64(test.amount)))
			want := []fundraiser.PayoutParams{{FundraiserID: 1, TreasurerID: treasurerID, Amount: 3000, Title: "Theatre deposit"}}
			if created := test.created(fundraisers); !slices.Equal(created, want) {
				t.Fatalf("created = %+v, want %+v", created, want)
			}
		})
	}
}

func TestCreatePayoutAndReturnRejected(t *testing.T) {
	missingFundraiser := strings.NewReplacer("/1/", "/99/")
	tests := map[string]struct {
		body      string
		userID    int64
		payoutErr error
		status    int
	}{
		"missing amount":      {`{"title":"Tickets"}`, treasurerID, nil, http.StatusBadRequest},
		"zero amount":         {`{"amount":0,"title":"Tickets"}`, treasurerID, nil, http.StatusBadRequest},
		"negative amount":     {`{"amount":-1,"title":"Tickets"}`, treasurerID, nil, http.StatusBadRequest},
		"missing title":       {`{"amount":3000}`, treasurerID, nil, http.StatusBadRequest},
		"blank title":         {`{"amount":3000,"title":"   "}`, treasurerID, nil, http.StatusBadRequest},
		"title too long":      {`{"amount":3000,"title":"` + strings.Repeat("a", 141) + `"}`, treasurerID, nil, http.StatusBadRequest},
		"above the paid out":  {validPayout, treasurerID, fundraiser.ErrReturnExceedsPaidOut, http.StatusConflict},
		"insufficient funds":  {validPayout, treasurerID, ledger.ErrInsufficientFunds, http.StatusUnprocessableEntity},
		"deleted meanwhile":   {validPayout, treasurerID, gorm.ErrRecordNotFound, http.StatusNotFound},
		"database down":       {validPayout, treasurerID, errors.New("database is down"), http.StatusInternalServerError},
		"parent of the class": {validPayout, parentID, nil, http.StatusForbidden},
		"not a member":        {validPayout, outsiderID, nil, http.StatusNotFound},
		"unauthorized":        {validPayout, 0, nil, http.StatusUnauthorized},
	}

	for _, path := range []string{payoutsPath, returnsPath} {
		for name, test := range tests {
			t.Run(path+" "+name, func(t *testing.T) {
				fundraisers := newFundraisers()
				fundraisers.add()
				fundraisers.payoutErr = test.payoutErr

				decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, path, test.body, test.userID), test.status)

				if len(fundraisers.paidOut) != 0 || len(fundraisers.returned) != 0 {
					t.Fatalf("payouts = %+v, returns = %+v, want none", fundraisers.paidOut, fundraisers.returned)
				}
			})
		}
		t.Run(path+" missing fundraiser", func(t *testing.T) {
			decode[map[string]any](t, serve(t, newFundraisers(), http.MethodPost, missingFundraiser.Replace(path), validPayout, treasurerID), http.StatusNotFound)
		})
	}
}

func TestInsufficientFundsNamesTheAccount(t *testing.T) {
	tests := map[string]string{
		payoutsPath: "not enough money in the fundraiser account",
		returnsPath: "insufficient funds",
	}

	for path, want := range tests {
		t.Run(path, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add()
			fundraisers.payoutErr = ledger.ErrInsufficientFunds

			got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, path, validPayout, treasurerID), http.StatusUnprocessableEntity)

			if got["error"] != want {
				t.Fatalf("error = %v, want %q", got["error"], want)
			}
		})
	}
}

func TestParentSeesPayoutsAndReturns(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	fundraisers.payouts = []fundraisermodel.Payout{payoutOf(42, -1000), payoutOf(41, 3000)}

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, payoutsPath, "", parentID), http.StatusOK)

	assertJSON(t, got, []map[string]any{payoutJSON(42, -1000), payoutJSON(41, 3000)})
}

func TestListPayoutsWithoutPayouts(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, payoutsPath, "", parentID), http.StatusOK)

	if got == nil || len(got) != 0 {
		t.Fatalf("payouts = %v, want an empty list", got)
	}
	decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, payoutsPath, "", outsiderID), http.StatusNotFound)
	decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, payoutsPath, "", 0), http.StatusUnauthorized)
}
