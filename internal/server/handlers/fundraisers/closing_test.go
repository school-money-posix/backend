package fundraisers

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"

	"gorm.io/gorm"
)

const closePath = fundraisersPath + "/1/close"

func TestCloseFundraiser(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()

	got := decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, closePath, "", treasurerID), http.StatusOK)

	want := theatreTrip(1, true)
	want["closedAt"] = paidAt.Format(time.RFC3339)
	assertJSON(t, got, want)
}

func TestCloseFundraiserRejected(t *testing.T) {
	tests := map[string]struct {
		path     string
		userID   int64
		closeErr error
		status   int
	}{
		"already closed":      {closePath, treasurerID, fundraiser.ErrClosed, http.StatusConflict},
		"deleted meanwhile":   {closePath, treasurerID, gorm.ErrRecordNotFound, http.StatusNotFound},
		"database down":       {closePath, treasurerID, errors.New("database is down"), http.StatusInternalServerError},
		"parent of the class": {closePath, parentID, nil, http.StatusForbidden},
		"not a member":        {closePath, outsiderID, nil, http.StatusNotFound},
		"missing fundraiser":  {fundraisersPath + "/99/close", treasurerID, nil, http.StatusNotFound},
		"unauthorized":        {closePath, 0, nil, http.StatusUnauthorized},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			added := fundraisers.add()
			fundraisers.closeErr = test.closeErr

			decode[map[string]any](t, serve(t, fundraisers, http.MethodPost, test.path, "", test.userID), test.status)

			if added.ClosedAt != nil {
				t.Fatal("the fundraiser was closed")
			}
		})
	}
}

func TestClosedFundraiserRejectsChanges(t *testing.T) {
	logoBody := `{"contentType":"image/png","size":2048}`
	tests := map[string]struct {
		method string
		path   string
		body   string
	}{
		"pay":                 {http.MethodPost, paymentsPath, validPayment},
		"withdraw":            {http.MethodPost, withdrawPath, ""},
		"payout":              {http.MethodPost, payoutsPath, validPayout},
		"return":              {http.MethodPost, returnsPath, validPayout},
		"update":              {http.MethodPut, fundraisersPath + "/1", validBody},
		"request logo upload": {http.MethodPost, fundraisersPath + "/1/logo/upload-url", logoBody},
		"confirm logo upload": {http.MethodPost, fundraisersPath + "/1/logo/uploaded", ""},
		"delete logo":         {http.MethodDelete, fundraisersPath + "/1/logo", ""},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add().ClosedAt = &paidAt
			fundraisers.payErr = fundraiser.ErrClosed
			fundraisers.withdrawErr = fundraiser.ErrClosed
			fundraisers.payoutErr = fundraiser.ErrClosed
			fundraisers.updateErr = fundraiser.ErrClosed

			got := decode[map[string]any](t, serve(t, fundraisers, test.method, test.path, test.body, treasurerID), http.StatusConflict)

			if got["error"] != "fundraiser is closed" {
				t.Fatalf("error = %v, want %q", got["error"], "fundraiser is closed")
			}
		})
	}
}
