package reports

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/report"
)

func detailText(t *testing.T, store fakeStore, path, filename string) string {
	t.Helper()
	rec := requestReport(t, testHandler(store), path, "3", 7)
	pages := readPDF(t, rec, filename)
	return strings.Join(strings.Fields(strings.Join(pages, " ")), " ")
}

func expectText(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(text, s) {
			t.Fatalf("missing %q in PDF: %s", s, text)
		}
	}
}

func settlementOperations(goal string) []report.Operation {
	var ops []report.Operation
	for i := range 12 {
		ops = append(ops, report.Operation{At: generated, Description: fmt.Sprintf("Closing refund for Jan Nowak · %sPayer %d", goal, i), Amount: -500})
	}
	for i := range 12 {
		ops = append(ops, report.Operation{At: generated.AddDate(0, 0, -1), Description: fmt.Sprintf("Payment for Jan Nowak · %sPayer %d", goal, i), Amount: 500})
	}
	return ops
}

func checkSettlement(t *testing.T, text string) {
	t.Helper()
	if strings.Count(text, "Closing refund for Jan Nowak") != 12 || strings.Count(text, "Payment for Jan Nowak") != 12 ||
		strings.Count(text, "Operations Date Description Amount") < 2 || strings.Contains(text, "Recent operations") {
		t.Fatalf("expected 24 individual operations with repeated headings: %s", text)
	}
}

func TestFundraiserReportPDF(t *testing.T) {
	base := class3B(t)
	data := &report.FundraiserReport{
		Goal: "Theatre trip", Class: base.Name, School: base.School, Treasurer: base.Treasurer, GeneratedAt: base.GeneratedAt,
		StartDate: base.Fundraisers[0].StartDate, EndDate: base.Fundraisers[0].EndDate, AmountPerChild: 4000,
	}
	download := func() string {
		return detailText(t, fakeStore{fundraiser: data}, "fundraisers", "fundraiser-report-Theatre-trip-2026-12-08.pdf")
	}
	empty := download()
	expectText(t, empty, "No children yet.", "No operations yet.", "Status Active", "Fundraiser account balance 0,00 zł")
	if strings.Contains(empty, "Closing refunds") {
		t.Fatal("empty report shows closing refunds")
	}
	data.Children = []report.FundraiserChild{
		{Name: "Jan Nowak", Contribution: report.Contribution{PaidAmount: 4000, Payable: true}},
		{Name: "Łucja Żak", Contribution: report.Contribution{PaidAmount: 2000, Payable: true, AmountDue: 2000}},
		{Name: "Ewa Nowak", Contribution: report.Contribution{Payable: true, AmountDue: 4000}},
	}
	data.TotalPayments, data.Balance, data.AmountDue = 6000, 6000, 6000
	expectText(t, download(), "Children Child Paid Amount due Status", "Jan Nowak 40,00 zł 0,00 zł Paid",
		"Łucja Żak 20,00 zł 20,00 zł Partially paid", "Ewa Nowak 0,00 zł 40,00 zł Unpaid", "Total 60,00 zł 60,00 zł")
	closed := time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC)
	data.ClosedAt = &closed
	data.AmountPerChild = 6000
	data.Children = []report.FundraiserChild{{Name: "Jan Nowak", HasLeft: true, Contribution: report.Contribution{PaidAmount: 6000}}}
	data.Balance, data.AmountDue, data.ClosingRefunds = 0, 0, 6000
	data.Operations = settlementOperations("")
	text := download()
	expectText(t, text, "Fundraiser report", "Theatre trip Class 3B · Szkoła Podstawowa nr 12 w Łodzi",
		"Dates 01.12–15.12.2026", "Treasurer Anna Kowalska", "Amount per child 60,00 zł", "Status Closed on 08.12.2026",
		"Total payments 60,00 zł", "Total payouts 0,00 zł", "Closing refunds 60,00 zł", "Fundraiser account balance 0,00 zł",
		"Jan Nowak (left the class) 60,00 zł — Paid", "Total 60,00 zł 0,00 zł",
		"Closing refund for Jan Nowak · Payer 11 −5,00 zł", "Payment for Jan Nowak · Payer 0 +5,00 zł")
	checkSettlement(t, text)
}

func TestFundraiserReportKeepsDatesAndAmountsTogether(t *testing.T) {
	base := class3B(t)
	data := &report.FundraiserReport{
		Goal: "Trip", Class: base.Name, School: base.School, Treasurer: base.Treasurer, GeneratedAt: base.GeneratedAt,
		StartDate:      time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC),
		EndDate:        time.Date(2027, 6, 28, 0, 0, 0, 0, time.UTC),
		AmountPerChild: 289500,
	}
	rec := requestReport(t, testHandler(fakeStore{fundraiser: data}), "fundraisers", "3", 7)
	pages := readPDF(t, rec, "fundraiser-report-Trip-2026-12-08.pdf")
	expectText(t, pages[0], "Dates\n28.09.2026–28.06.2027", "Amount per child\n2\u00a0895,00\u00a0zł")
}

func TestLongChildNameIsCompleteInBothReports(t *testing.T) {
	base := class3B(t)
	const name = "Małgorzata Aleksandra Zofia Katarzyna Kowalska-Wiśniewska Nowak"
	child := &report.ChildReport{Name: name, GeneratedAt: base.GeneratedAt, PeriodStart: base.PeriodStart}
	text := detailText(t, fakeStore{child: child}, "children", "child-report-Małgorzata-Aleksandra-Zofia-Katarzyna-Kowalska-Wiś-2026-12-08.pdf")
	expectText(t, text, name+" No class")

	fund := &report.FundraiserReport{
		Goal: "Trip", Class: base.Name, School: base.School, Treasurer: base.Treasurer, GeneratedAt: base.GeneratedAt,
		StartDate: base.Fundraisers[0].StartDate, EndDate: base.Fundraisers[0].EndDate, AmountPerChild: 4000,
		TotalPayments: 1000, Balance: 1000, AmountDue: 3000,
		Children: []report.FundraiserChild{{
			Name: name, Contribution: report.Contribution{PaidAmount: 1000, AmountDue: 3000, Payable: true},
		}},
	}
	text = detailText(t, fakeStore{fundraiser: fund}, "fundraisers", "fundraiser-report-Trip-2026-12-08.pdf")
	expectText(t, text, name+" 10,00 zł 30,00 zł Partially paid")
}

func TestChildReportPDFWithoutApprovalKeepsQualifyingHistory(t *testing.T) {
	base := class3B(t)
	data := &report.ChildReport{Name: "Jan Nowak", GeneratedAt: base.GeneratedAt, PeriodStart: base.PeriodStart}
	download := func() string {
		return detailText(t, fakeStore{child: data}, "children", "child-report-Jan-Nowak-2026-12-08.pdf")
	}
	empty := download()
	expectText(t, empty, "Child report", "Jan Nowak No class · school year 2026/2027", "Treasurer —", "Fundraisers 0", "Amount due 0,00 zł", "No fundraisers yet.", "No operations yet.")
	data.TotalPayments, data.ClosingRefunds = 6000, 6000
	data.HasEarlierActivity = true
	data.Fundraisers = []report.ChildFundraiser{{
		Goal: "Trip", StartDate: base.PeriodStart.AddDate(0, -1, 0), EndDate: base.PeriodStart, AmountPerChild: 6000, Closed: true,
		Contribution: report.Contribution{PaidAmount: 6000},
	}}
	data.Operations = settlementOperations("Trip · ")
	data.Operations[len(data.Operations)-1].At = data.Fundraisers[0].StartDate
	text := download()
	expectText(t, text, "No class · school year 2026/2027", "Report period 01.09.2026 – 08.12.2026", "Treasurer —", "Fundraisers 1",
		"Totals include activity before 1 September for the fundraisers shown.", "Total payments 60,00 zł", "Closing refunds 60,00 zł",
		"Fundraiser Dates Amount Paid Amount due Status", "Trip (closed) 01.08–01.09.2026 60,00 zł 60,00 zł — Paid",
		"Total 60,00 zł 0,00 zł", "Closing refund for Jan Nowak · Trip · Payer 11 −5,00 zł", "Payment for Jan Nowak · Trip · Payer 0 +5,00 zł")
	checkSettlement(t, text)
}

func TestChildReportPDFWithCurrentClassOnly(t *testing.T) {
	base := class3B(t)
	data := &report.ChildReport{
		Name: "Łucja Żak", Class: base.Name, School: base.School, Treasurer: base.Treasurer, GeneratedAt: base.GeneratedAt, PeriodStart: base.PeriodStart,
		TotalPayments: 2500, AmountDue: 3500,
		Fundraisers: []report.ChildFundraiser{{
			Goal: "Zoo", StartDate: base.Fundraisers[0].StartDate, EndDate: base.Fundraisers[0].EndDate, AmountPerChild: 6000,
			Contribution: report.Contribution{PaidAmount: 2500, AmountDue: 3500, Payable: true},
		}},
		Operations: []report.Operation{{At: generated, Description: "Payment for Łucja Żak · Zoo · Anna Kowalska", Amount: 2500}},
	}
	text := detailText(t, fakeStore{child: data}, "children", "child-report-Łucja-Żak-2026-12-08.pdf")
	expectText(t, text, "Łucja Żak Class 3B · Szkoła Podstawowa nr 12 w Łodzi · school year 2026/2027", "Treasurer Anna Kowalska",
		"Fundraisers 1", "Total payments 25,00 zł", "Amount due 35,00 zł", "Zoo 01.12–15.12.2026 60,00 zł 25,00 zł 35,00 zł Partially paid",
		"Payment for Łucja Żak · Zoo · Anna Kowalska +25,00 zł")
	if strings.Contains(text, "Closing refunds") || strings.Contains(text, "before 1 September") {
		t.Fatalf("unexpected refund card or note: %s", text)
	}
}
