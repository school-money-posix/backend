package fundraisers

import (
	"errors"
	"net/http"
	"testing"

	"school-money-posix/backend/internal/database/fundraiser"
	"school-money-posix/backend/internal/model"
)

const (
	surplusRefundsPath = fundraisersPath + "/1/surplus-refunds"
	previewPath        = surplusRefundsPath + "/preview"
)

var (
	childJSON  = map[string]any{"id": 11.0, "firstName": "Ola", "lastName": "Nowak", "avatarUrl": nil}
	parentJSON = map[string]any{"id": 2.0, "firstName": "Piotr", "lastName": "Nowak", "avatarUrl": nil}
)

func TestTreasurerPreviewsSurplusRefunds(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	fundraisers.previews = []fundraiser.SurplusRefundPreview{{Child: child, PaidBy: parent, PaidAmount: 4000, Amount: 222}}

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, previewPath, "", treasurerID), http.StatusOK)

	assertJSON(t, got, []map[string]any{{"child": childJSON, "paidBy": parentJSON, "paidAmount": 4000.0, "amount": 222.0}})
}

func TestPreviewSurplusRefundsRejected(t *testing.T) {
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
		"missing fundraiser":  {fundraisersPath + "/99/surplus-refunds/preview", treasurerID, false, nil, http.StatusNotFound},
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
			fundraisers.surplusErr = test.err

			decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, test.path, "", test.userID), test.status)
		})
	}
}

func TestParentSeesSurplusRefunds(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add().ClosedAt = &paidAt
	fundraisers.refunds = []fundraiser.SurplusRefund{{
		FundraiserSurplusRefund: model.FundraiserSurplusRefund{ID: 51, Child: child, Amount: 222, CreatedAt: paidAt},
		PaidBy:                  parent,
	}}

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, surplusRefundsPath, "", parentID), http.StatusOK)

	assertJSON(t, got, []map[string]any{{
		"id":        51.0,
		"child":     childJSON,
		"paidBy":    parentJSON,
		"amount":    222.0,
		"createdAt": "2027-01-12T09:00:00Z",
	}})
}

func TestListSurplusRefundsWithoutRefunds(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, surplusRefundsPath, "", parentID), http.StatusOK)

	if got == nil || len(got) != 0 {
		t.Fatalf("surplus refunds = %v, want an empty list", got)
	}
	decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, surplusRefundsPath, "", outsiderID), http.StatusNotFound)
	fundraisers.surplusErr = errors.New("database is down")
	decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, surplusRefundsPath, "", parentID), http.StatusInternalServerError)
}
