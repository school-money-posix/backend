package reports

import (
	"fmt"
	"strconv"

	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/reportpdf"
)

func classDocument(r *report.ClassReport) reportpdf.Document {
	period := formatPeriod(r.PeriodStart, r.GeneratedAt, r.HasEarlierActivity)
	doc := reportpdf.Document{
		Kind:        "Class report",
		Title:       "Report of class " + r.Name,
		Subtitle:    r.School + " · " + period.schoolYear,
		GeneratedAt: r.GeneratedAt.Format(date + ", 15:04"),
		Note:        period.note,
		Facts: []reportpdf.Fact{
			period.fact,
			{Label: "Treasurer", Value: r.Treasurer},
			{Label: "Children in class", Value: strconv.FormatInt(r.ChildrenCount, 10)},
		},
		Cards: []reportpdf.Fact{
			{Label: "Total payments", Value: money(r.TotalPayments)},
			{Label: "Total payouts", Value: money(r.TotalPayouts)},
		},
		Tables: []reportpdf.Table{fundraisersTable(r), operationsTable("Recent operations", r.Operations, r.GeneratedAt.Location())},
	}
	addReportTotal(&doc, r.ClosingRefunds, "Fundraiser accounts balance", r.Balance)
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
		} else if f.IsBlocked {
			status = reportpdf.Cell{Text: "Blocked", Style: reportpdf.NegativeBadge}
		}
		table.Rows = append(table.Rows, []reportpdf.Cell{
			{Text: f.Goal}, {Text: dateRange(f.StartDate, f.EndDate)}, {Text: money(f.AmountPerChild)},
			{Text: fmt.Sprintf("%d/%d", f.PaidInFullCount, f.ChildrenCount)}, {Text: money(f.CollectedAmount)}, status,
		})
	}
	return table
}
