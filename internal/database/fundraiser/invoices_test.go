package fundraiser_test

import (
	"errors"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/dbtest"
	"school-money-posix/backend/internal/database/fundraiser"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"

	"gorm.io/gorm"
)

var invoiceDate = time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)

func newInvoice(fundraiserID int64, fileID string) fundraisermodel.Invoice {
	return fundraisermodel.Invoice{
		FundraiserID: fundraiserID,
		FileID:       fileID,
		Description:  "Theatre tickets",
		Amount:       48000,
		Date:         invoiceDate,
	}
}

func createInvoice(t *testing.T, repo fundraiser.FundraiserRepository, fundraiserID int64, fileID string) *fundraisermodel.Invoice {
	t.Helper()
	invoice, err := repo.CreateInvoice(t.Context(), newInvoice(fundraiserID, fileID))
	if err != nil {
		t.Fatalf("CreateInvoice: %v", err)
	}
	return invoice
}

func TestCreateInvoiceSavesItsDetails(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	trip := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))

	created := createInvoice(t, repo, trip.ID, "tickets")

	saved, err := repo.GetInvoice(t.Context(), trip.ID, created.ID)
	if err != nil {
		t.Fatalf("GetInvoice: %v", err)
	}
	if saved.FundraiserID != trip.ID || saved.FileID != "tickets" || saved.Description != "Theatre tickets" || saved.Amount != 48000 {
		t.Fatalf("GetInvoice = %+v, want the given details", saved)
	}
	if !saved.Date.Equal(invoiceDate) {
		t.Fatalf("invoice date = %v, want %v", saved.Date, invoiceDate)
	}
}

func TestInvoicesBelongToOneFundraiser(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	classID := createClass(t, db, createUser(t, db))
	trip, cinema := createFundraiser(t, repo, classID), createFundraiser(t, repo, classID)
	tickets := createInvoice(t, repo, trip.ID, "tickets")
	bus := createInvoice(t, repo, trip.ID, "bus")

	invoices, err := repo.ListInvoices(t.Context(), trip.ID)
	if err != nil {
		t.Fatalf("ListInvoices: %v", err)
	}
	if len(invoices) != 2 || invoices[0].ID != bus.ID || invoices[1].ID != tickets.ID {
		t.Fatalf("ListInvoices = %+v, want invoices %d and %d", invoices, bus.ID, tickets.ID)
	}

	invoices, err = repo.ListInvoices(t.Context(), cinema.ID)
	if err != nil {
		t.Fatalf("ListInvoices of another fundraiser: %v", err)
	}
	if len(invoices) != 0 {
		t.Fatalf("ListInvoices of another fundraiser = %+v, want none", invoices)
	}
	if _, err := repo.GetInvoice(t.Context(), cinema.ID, tickets.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("GetInvoice through another fundraiser error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}

func TestClosedFundraiserKeepsItsInvoicesAndTakesNoNewOnes(t *testing.T) {
	setup := setUpWithdrawal(t)
	tickets := createInvoice(t, setup.repo, setup.trip.ID, "tickets")
	setup.closeTrip(t)

	_, err := setup.repo.CreateInvoice(t.Context(), newInvoice(setup.trip.ID, "bus"))

	if !errors.Is(err, fundraiser.ErrClosed) {
		t.Fatalf("CreateInvoice error = %v, want %v", err, fundraiser.ErrClosed)
	}
	invoices, err := setup.repo.ListInvoices(t.Context(), setup.trip.ID)
	if err != nil {
		t.Fatalf("ListInvoices: %v", err)
	}
	if len(invoices) != 1 || invoices[0].ID != tickets.ID {
		t.Fatalf("ListInvoices = %+v, want only invoice %d", invoices, tickets.ID)
	}
}

func TestCreateInvoiceRejectsAmountThatIsNotPositive(t *testing.T) {
	db := dbtest.DB(t)
	repo := fundraiser.NewFundraiserRepository(db)
	trip := createFundraiser(t, repo, createClass(t, db, createUser(t, db)))
	invoice := newInvoice(trip.ID, "tickets")
	invoice.Amount = 0

	_, err := repo.CreateInvoice(t.Context(), invoice)

	if !errors.Is(err, gorm.ErrCheckConstraintViolated) {
		t.Fatalf("CreateInvoice error = %v, want %v", err, gorm.ErrCheckConstraintViolated)
	}
}

func TestCreateInvoiceOfMissingFundraiser(t *testing.T) {
	repo := fundraiser.NewFundraiserRepository(dbtest.DB(t))

	_, err := repo.CreateInvoice(t.Context(), newInvoice(999, "tickets"))

	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("CreateInvoice error = %v, want %v", err, gorm.ErrRecordNotFound)
	}
}
