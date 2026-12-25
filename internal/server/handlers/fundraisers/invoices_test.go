package fundraisers

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/fundraiser"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

const (
	invoicesPath      = fundraisersPath + "/1/invoices"
	invoiceUploadPath = invoicesPath + "/upload-url"
	uploadID          = "0b8f1c5e-6a52-4c1f-9d3e-2f7a8b9c0d1e"
	stagedInvoice     = "uploads/fundraiser-invoices/1/" + uploadID
	validUpload       = `{"contentType":"application/pdf","size":10485760}`
	validInvoice      = `{"uploadId":"` + uploadID + `","description":"  Theatre tickets ","amount":48000,"date":"2027-01-15"}`
)

func TestEveryInvoiceUploadHasItsOwnKey(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	uploadIDs := map[any]bool{}

	for _, contentType := range []string{"application/pdf", "image/jpeg", "image/png"} {
		store := &fakeStore{}
		body := `{"contentType":"` + contentType + `","size":1}`
		got := decode[map[string]any](t, serveWith(t, fundraisers, store, http.MethodPost, invoiceUploadPath, body, treasurerID), http.StatusOK)

		wantKey := "uploads/fundraiser-invoices/1/" + got["uploadId"].(string)
		if store.presigned != wantKey || got["uploadUrl"] != testStorageURL+"upload/"+wantKey {
			t.Fatalf("upload = %v to %q, want key %q", got, store.presigned, wantKey)
		}
		uploadIDs[got["uploadId"]] = true
	}

	if len(uploadIDs) != 3 {
		t.Fatalf("upload ids = %v, want 3 different ones", uploadIDs)
	}
}

func TestInvoiceUploadRejected(t *testing.T) {
	tests := map[string]struct {
		body   string
		userID int64
		closed bool
		status int
	}{
		"other file type":     {`{"contentType":"text/html","size":1}`, treasurerID, false, http.StatusBadRequest},
		"empty file":          {`{"contentType":"application/pdf","size":0}`, treasurerID, false, http.StatusBadRequest},
		"file too large":      {`{"contentType":"application/pdf","size":10485761}`, treasurerID, false, http.StatusBadRequest},
		"closed fundraiser":   {validUpload, treasurerID, true, http.StatusConflict},
		"parent of the class": {validUpload, parentID, false, http.StatusForbidden},
		"not a member":        {validUpload, outsiderID, false, http.StatusNotFound},
		"unauthorized":        {validUpload, 0, false, http.StatusUnauthorized},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers, store := newFundraisers(), &fakeStore{}
			trip := fundraisers.add()
			if test.closed {
				trip.ClosedAt = &paidAt
			}

			decode[map[string]any](t, serveWith(t, fundraisers, store, http.MethodPost, invoiceUploadPath, test.body, test.userID), test.status)

			if store.presigned != "" {
				t.Fatalf("presigned %q, want nothing", store.presigned)
			}
		})
	}
}

func TestCreateInvoiceKeepsTheUploadedFile(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()
	store := &fakeStore{objects: map[string]bool{stagedInvoice: true}}

	got := decode[map[string]any](t, serveWith(t, fundraisers, store, http.MethodPost, invoicesPath, validInvoice, treasurerID), http.StatusCreated)

	assertJSON(t, got, map[string]any{"id": 1, "description": "Theatre tickets", "amount": 48000, "date": "2027-01-15"})
	if len(fundraisers.invoices) != 1 || fundraisers.invoices[0].FundraiserID != 1 {
		t.Fatalf("invoices = %+v, want one of fundraiser 1", fundraisers.invoices)
	}
	want := []string{"invoices/" + fundraisers.invoices[0].FileID}
	if files := slices.Collect(maps.Keys(store.objects)); !slices.Equal(files, want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
}

func TestCreateInvoiceRejected(t *testing.T) {
	change := func(old, new string) string { return strings.Replace(validInvoice, old, new, 1) }
	tests := map[string]struct {
		body       string
		userID     int64
		closed     bool
		invoiceErr error
		status     int
	}{
		"missing upload id":    {change(uploadID, ""), treasurerID, false, nil, http.StatusBadRequest},
		"upload id is a path":  {change(uploadID, "../2/"+uploadID), treasurerID, false, nil, http.StatusBadRequest},
		"another upload":       {change("0b8f", "1b8f"), treasurerID, false, nil, http.StatusConflict},
		"blank description":    {change("Theatre tickets", ""), treasurerID, false, nil, http.StatusBadRequest},
		"description too long": {change("Theatre tickets", strings.Repeat("a", 141)), treasurerID, false, nil, http.StatusBadRequest},
		"zero amount":          {change("48000", "0"), treasurerID, false, nil, http.StatusBadRequest},
		"negative amount":      {change("48000", "-1"), treasurerID, false, nil, http.StatusBadRequest},
		"not a date":           {change("2027-01-15", "2027-02-30"), treasurerID, false, nil, http.StatusBadRequest},
		"closed fundraiser":    {validInvoice, treasurerID, true, nil, http.StatusConflict},
		"closed meanwhile":     {validInvoice, treasurerID, false, fundraiser.ErrClosed, http.StatusConflict},
		"deleted meanwhile":    {validInvoice, treasurerID, false, gorm.ErrRecordNotFound, http.StatusNotFound},
		"database down":        {validInvoice, treasurerID, false, errors.New("database is down"), http.StatusInternalServerError},
		"parent of the class":  {validInvoice, parentID, false, nil, http.StatusForbidden},
		"not a member":         {validInvoice, outsiderID, false, nil, http.StatusNotFound},
		"unauthorized":         {validInvoice, 0, false, nil, http.StatusUnauthorized},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			trip := fundraisers.add()
			if test.closed {
				trip.ClosedAt = &paidAt
			}
			fundraisers.invoiceErr = test.invoiceErr
			store := &fakeStore{objects: map[string]bool{stagedInvoice: true}}

			decode[map[string]any](t, serveWith(t, fundraisers, store, http.MethodPost, invoicesPath, test.body, test.userID), test.status)

			if len(fundraisers.invoices) != 0 {
				t.Fatalf("invoices = %+v, want none", fundraisers.invoices)
			}
			if files := slices.Collect(maps.Keys(store.objects)); !slices.Equal(files, []string{stagedInvoice}) {
				t.Fatalf("files = %v, want only the uploaded one", files)
			}
		})
	}
}

func theatreInvoice() fundraisermodel.Invoice {
	return fundraisermodel.Invoice{
		ID:           7,
		FundraiserID: 1,
		FileID:       "tickets",
		Description:  "Theatre tickets",
		Amount:       48000,
		Date:         time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC),
	}
}

func TestParentSeesAndDownloadsInvoicesOfClosedFundraiser(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add().ClosedAt = &paidAt
	fundraisers.invoices = []fundraisermodel.Invoice{theatreInvoice()}

	list := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, invoicesPath, "", parentID), http.StatusOK)
	download := decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, invoicesPath+"/7/download-url", "", parentID), http.StatusOK)

	assertJSON(t, list, []map[string]any{{"id": 7, "description": "Theatre tickets", "amount": 48000, "date": "2027-01-15"}})
	assertJSON(t, download, map[string]any{"downloadUrl": testStorageURL + "download/invoices/tickets"})
}

func TestListInvoicesWithoutInvoices(t *testing.T) {
	fundraisers := newFundraisers()
	fundraisers.add()

	got := decode[[]map[string]any](t, serve(t, fundraisers, http.MethodGet, invoicesPath, "", parentID), http.StatusOK)

	if got == nil || len(got) != 0 {
		t.Fatalf("invoices = %v, want an empty list", got)
	}
}

func TestInvoicesNotAvailable(t *testing.T) {
	downloadPath := invoicesPath + "/7/download-url"
	tests := map[string]struct {
		path       string
		userID     int64
		invoiceErr error
		status     int
	}{
		"list as an outsider":        {invoicesPath, outsiderID, nil, http.StatusNotFound},
		"list unauthorized":          {invoicesPath, 0, nil, http.StatusUnauthorized},
		"list with database down":    {invoicesPath, parentID, errors.New("database is down"), http.StatusInternalServerError},
		"file as an outsider":        {downloadPath, outsiderID, nil, http.StatusNotFound},
		"file unauthorized":          {downloadPath, 0, nil, http.StatusUnauthorized},
		"file with database down":    {downloadPath, parentID, errors.New("database is down"), http.StatusInternalServerError},
		"file of a missing invoice":  {invoicesPath + "/8/download-url", parentID, nil, http.StatusNotFound},
		"invoice id is not a number": {invoicesPath + "/abc/download-url", parentID, nil, http.StatusNotFound},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			fundraisers := newFundraisers()
			fundraisers.add()
			fundraisers.invoices = []fundraisermodel.Invoice{theatreInvoice()}
			fundraisers.invoiceErr = test.invoiceErr

			decode[map[string]any](t, serve(t, fundraisers, http.MethodGet, test.path, "", test.userID), test.status)
		})
	}
}
