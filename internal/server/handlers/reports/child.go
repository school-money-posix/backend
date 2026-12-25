package reports

import (
	"fmt"
	"strconv"

	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/reportpdf"
)

func childDocument(r *report.ChildReport) reportpdf.Document {
	class, treasurer := "No class", "—"
	if r.Class != "" {
		class = "Class " + r.Class + " · " + r.School
		treasurer = r.Treasurer
	}
	year := r.PeriodStart.Year()
	doc := reportpdf.Document{
		Kind: "Child report", Title: r.Name,
		Subtitle:    fmt.Sprintf("%s · school year %d/%d", class, year, year+1),
		GeneratedAt: r.GeneratedAt.Format(date + ", 15:04"),
		Facts: []reportpdf.Fact{
			{Label: "Report period", Value: r.PeriodStart.Format(date) + " – " + r.GeneratedAt.Format(date)},
			{Label: "Treasurer", Value: treasurer},
			{Label: "Fundraisers", Value: strconv.Itoa(len(r.Fundraisers))},
		},
		Cards:  []reportpdf.Fact{{Label: "Total payments", Value: money(r.TotalPayments)}},
		Tables: []reportpdf.Table{childFundraisersTable(r), operationsTable("Operations", r.Operations, r.GeneratedAt.Location())},
	}
	if r.HasEarlierActivity {
		doc.Note = earlierActivityNote
	}
	if r.ClosingRefunds > 0 {
		doc.Cards = append(doc.Cards, reportpdf.Fact{Label: "Closing refunds", Value: money(r.ClosingRefunds)})
	}
	doc.Cards = append(doc.Cards, reportpdf.Fact{Label: "Amount due", Value: money(r.AmountDue)})
	return doc
}

func childFundraisersTable(r *report.ChildReport) reportpdf.Table {
	table := reportpdf.Table{
		Title: "Fundraisers", Empty: "No fundraisers yet.",
		Columns: []reportpdf.Column{
			{Title: "Fundraiser", Share: 24, Wrap: true},
			{Title: "Dates", Share: 19},
			{Title: "Amount", Share: 12, Right: true},
			{Title: "Paid", Share: 13, Right: true},
			{Title: "Amount due", Share: 15, Right: true},
			{Title: "Status", Share: 17},
		},
		Total: []reportpdf.Cell{{Text: "Total"}, {}, {}, {Text: money(r.TotalPayments)}, {Text: money(r.AmountDue)}, {}},
	}
	for _, f := range r.Fundraisers {
		goal := f.Goal
		if f.Closed {
			goal += " (closed)"
		}
		table.Rows = append(table.Rows, []reportpdf.Cell{
			{Text: goal}, {Text: dateRange(f.StartDate, f.EndDate)}, {Text: money(f.AmountPerChild)},
			{Text: money(f.Paid)}, {Text: amountDue(f.Contribution)}, paymentStatus(f.Paid, f.AmountPerChild),
		})
	}
	return table
}
