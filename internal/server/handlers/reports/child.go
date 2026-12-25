package reports

import (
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
	period := formatPeriod(r.PeriodStart, r.GeneratedAt, r.HasEarlierActivity)
	doc := reportpdf.Document{
		Kind: "Child report", Title: r.Name,
		Subtitle:    class + " · " + period.schoolYear,
		GeneratedAt: r.GeneratedAt.Format(date + ", 15:04"),
		Note:        period.note,
		Facts: []reportpdf.Fact{
			period.fact,
			{Label: "Treasurer", Value: treasurer},
			{Label: "Fundraisers", Value: strconv.Itoa(len(r.Fundraisers))},
		},
		Cards:  []reportpdf.Fact{{Label: "Total payments", Value: money(r.TotalPayments)}},
		Tables: []reportpdf.Table{childFundraisersTable(r), operationsTable("Operations", r.Operations, r.GeneratedAt.Location())},
	}
	addReportTotal(&doc, r.ClosingRefunds, "Amount due", r.AmountDue)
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
			{Text: money(f.PaidAmount)}, {Text: amountDue(f.Contribution)}, paymentStatus(f.PaidAmount, f.AmountPerChild),
		})
	}
	return table
}
