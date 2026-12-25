package reports

import (
	"fmt"
	"strconv"
	"time"

	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/reportpdf"
)

const date = "02.01.2006"

func classDocument(r *report.ClassReport) reportpdf.Document {
	year := r.PeriodStart.Year()
	doc := reportpdf.Document{
		Kind:        "Class report",
		Title:       "Report of class " + r.Name,
		Subtitle:    fmt.Sprintf("%s · school year %d/%d", r.School, year, year+1),
		GeneratedAt: r.GeneratedAt.Format(date + ", 15:04"),
		Facts: []reportpdf.Fact{
			{Label: "Report period", Value: r.PeriodStart.Format(date) + " – " + r.GeneratedAt.Format(date)},
			{Label: "Treasurer", Value: r.Treasurer},
			{Label: "Children in class", Value: strconv.FormatInt(r.ChildrenCount, 10)},
		},
		Cards: []reportpdf.Fact{
			{Label: "Total payments", Value: money(r.TotalPayments)},
			{Label: "Total payouts", Value: money(r.TotalPayouts)},
		},
		Tables: []reportpdf.Table{fundraisersTable(r), operationsTable(r.Operations, r.GeneratedAt.Location())},
	}
	if r.HasEarlierActivity {
		doc.Note = "Totals include activity before 1 September for the fundraisers shown."
	}
	if r.ClosingRefunds > 0 {
		doc.Cards = append(doc.Cards, reportpdf.Fact{Label: "Closing refunds", Value: money(r.ClosingRefunds)})
	}
	doc.Cards = append(doc.Cards, reportpdf.Fact{Label: "Fundraiser accounts balance", Value: money(r.Balance)})
	return doc
}

func fundraisersTable(r *report.ClassReport) reportpdf.Table {
	table := reportpdf.Table{
		Title: "Class fundraisers",
		Empty: "No fundraisers in this class yet.",
		Columns: []reportpdf.Column{
			{Title: "Fundraiser", Share: 31, Wrap: true},
			{Title: "Dates", Share: 19},
			{Title: "Amount", Share: 11, Right: true},
			{Title: "Paid", Share: 11, Right: true},
			{Title: "Collected", Share: 15, Right: true},
			{Title: "Status", Share: 13},
		},
		Total: []reportpdf.Cell{{Text: "Total"}, {}, {}, {}, {Text: money(r.TotalPayments)}, {}},
	}
	for _, f := range r.Fundraisers {
		status := reportpdf.Cell{Text: "Active", Style: reportpdf.PositiveBadge}
		if f.Closed {
			status = reportpdf.Cell{Text: "Closed", Style: reportpdf.Badge}
		}
		table.Rows = append(table.Rows, []reportpdf.Cell{
			{Text: f.Goal}, {Text: dateRange(f.StartDate, f.EndDate)}, {Text: money(f.AmountPerChild)},
			{Text: fmt.Sprintf("%d/%d", f.Paid, f.ChildrenCount)}, {Text: money(f.CollectedAmount)}, status,
		})
	}
	return table
}

func operationsTable(operations []report.Operation, zone *time.Location) reportpdf.Table {
	table := reportpdf.Table{
		Title: "Recent operations",
		Empty: "No operations yet.",
		Columns: []reportpdf.Column{
			{Title: "Date", Share: 14},
			{Title: "Description", Share: 65, Wrap: true},
			{Title: "Amount", Share: 21, Right: true},
		},
	}
	for _, op := range operations {
		var amount reportpdf.Cell
		if op.Amount > 0 {
			amount = reportpdf.Cell{Text: "+" + money(op.Amount), Style: reportpdf.Positive}
		} else {
			amount.Text = "−" + money(-op.Amount)
		}
		table.Rows = append(table.Rows, []reportpdf.Cell{
			{Text: op.At.In(zone).Format(date)}, {Text: op.Description}, amount,
		})
	}
	return table
}

func dateRange(start, end time.Time) string {
	format := "02.01"
	if start.Year() != end.Year() {
		format = date
	}
	return start.Format(format) + "–" + end.Format(date)
}

func money(grosze int64) string {
	whole := strconv.FormatInt(grosze/100, 10)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "\u00a0" + whole[i:]
	}
	return fmt.Sprintf("%s,%02d\u00a0zł", whole, grosze%100)
}
