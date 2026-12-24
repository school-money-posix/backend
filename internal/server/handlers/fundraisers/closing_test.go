package fundraisers

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"

	"gorm.io/gorm"
)

const (
	closePath   = fundraisersPath + "/1/close"
	previewPath = fundraisersPath + "/1/closing-refunds/preview"
)

var (
	childJSON  = map[string]any{"id": 11.0, "firstName": "Ola", "lastName": "Nowak", "avatarUrl": nil}
	parentJSON = map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil}
)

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

func TestTreasurerPreviewsClosingRefunds(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	fundraisers.previews = []fundraiser.ClosingRefundPreview{{Child: child, PaidBy: parent, PaidAmount: 4000, Amount: 222}}

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, previewPath, "", treasurerID), http.StatusOK)

	assertJSON(t, got, []map[string]any{{"child": childJSON, "paidBy": parentJSON, "paidAmount": 4000.0, "amount": 222.0}})
}

func TestPreviewClosingRefundsRejected(t *testing.T) {
	tests := map[string]struct {
		path   string
		userID int64
		closed bool
		err    error
		status int
	}{
		"closed":              {previewPath, treasurerID, true, nil, http.StatusConflict},
		"parent of the class": {previewPath, parentID, false, nil, http.StatusForbidden},
		"not a member":        {previewPath, outsiderID, false, nil, http.StatusNotFound},
		"missing fundraiser":  {fundraisersPath + "/99/closing-refunds/preview", treasurerID, false, nil, http.StatusNotFound},
		"database down":       {previewPath, treasurerID, false, errors.New("database is down"), http.StatusInternalServerError},
		"unauthorized":        {previewPath, 0, false, nil, http.StatusUnauthorized},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			added := fundraisers.add()
			if test.closed {
				added.ClosedAt = &paidAt
			}
			fundraisers.previewErr = test.err

			decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, test.path, "", test.userID), test.status)
		})
	}
}
