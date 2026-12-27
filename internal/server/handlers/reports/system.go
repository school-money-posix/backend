package reports

import (
	"strconv"

	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/reportpdf"
)

func systemDocument(r *report.SystemReport) reportpdf.Document {
	period := formatPeriod(r.PeriodStart, r.GeneratedAt, false)
	period.fact.SingleLine = true
	doc := reportpdf.Document{
		Kind: "System report", Title: "System report",
		Subtitle:    "All classes · " + period.schoolYear,
		GeneratedAt: r.GeneratedAt.Format(date + ", 15:04"),
		Note:        "Totals cover the whole history of the fundraisers open now or closed since 1 September.",
		Facts: []reportpdf.Fact{
			period.fact,
			{Label: "Users", Value: strconv.FormatInt(r.UsersCount, 10)},
			{Label: "Classes", Value: strconv.Itoa(len(r.Classes))},
			{Label: "Children in classes", Value: strconv.FormatInt(r.ChildrenCount, 10)},
		},
		Cards: []reportpdf.Fact{
			{Label: "Total payments", Value: money(r.TotalPayments)},
			{Label: "Total payouts", Value: money(r.TotalPayouts)},
		},
		Tables: []reportpdf.Table{classesTable(r)},
	}
	addReportTotal(&doc, r.ClosingRefunds, "Fundraiser accounts balance", r.Balance)
	return doc
}

func classesTable(r *report.SystemReport) reportpdf.Table {
	table := reportpdf.Table{
		Title: "Classes",
		Empty: "No classes yet.",
		Columns: []reportpdf.Column{
			{Title: "Class", Share: 27, Wrap: true},
			{Title: "Treasurer", Share: 19, Wrap: true},
			{Title: "Children", Share: 11, Right: true},
			{Title: "Fundraisers", Share: 13, Right: true},
			{Title: "Collected", Share: 15, Right: true},
			{Title: "Balance", Share: 15, Right: true},
		},
		Total: []reportpdf.Cell{
			{Text: "Total"}, {}, {Text: strconv.FormatInt(r.ChildrenCount, 10)}, {Text: strconv.FormatInt(r.FundraisersCount, 10)},
			{Text: money(r.TotalPayments)}, {Text: money(r.Balance)},
		},
	}
	for _, c := range r.Classes {
		name := c.Name
		if c.IsBlocked {
			name += " (blocked)"
		}
		table.Rows = append(table.Rows, []reportpdf.Cell{
			{Text: name + " · " + c.School}, {Text: c.Treasurer},
			{Text: strconv.FormatInt(c.ChildrenCount, 10)}, {Text: strconv.FormatInt(c.FundraisersCount, 10)},
			{Text: money(c.CollectedAmount)}, {Text: money(c.Balance)},
		})
	}
	return table
}
