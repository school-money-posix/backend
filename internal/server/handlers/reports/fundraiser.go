package reports

import (
	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/reportpdf"
)

func fundraiserDocument(r *report.FundraiserReport) reportpdf.Document {
	status := "Active"
	if r.ClosedAt != nil {
		status = "Closed on " + r.ClosedAt.In(r.GeneratedAt.Location()).Format(date)
	} else if r.IsBlocked {
		status = "Blocked"
	}
	doc := reportpdf.Document{
		Kind: "Fundraiser report", Title: r.Goal, Subtitle: "Class " + r.Class + " · " + r.School,
		GeneratedAt: r.GeneratedAt.Format(date + ", 15:04"),
		Facts: []reportpdf.Fact{
			{Label: "Dates", Value: dateRange(r.StartDate, r.EndDate), SingleLine: true},
			{Label: "Treasurer", Value: r.Treasurer},
			{Label: "Amount per child", Value: money(r.AmountPerChild), SingleLine: true},
			{Label: "Status", Value: status},
		},
		Cards: []reportpdf.Fact{
			{Label: "Total payments", Value: money(r.TotalPayments)},
			{Label: "Total payouts", Value: money(r.TotalPayouts)},
		},
		Tables: []reportpdf.Table{childrenTable(r), operationsTable("Operations", r.Operations, r.GeneratedAt.Location())},
	}
	addReportTotal(&doc, r.ClosingRefunds, "Fundraiser account balance", r.Balance)
	return doc
}

func childrenTable(r *report.FundraiserReport) reportpdf.Table {
	table := reportpdf.Table{
		Title: "Children", Empty: "No children yet.",
		Columns: []reportpdf.Column{
			{Title: "Child", Share: 43, Wrap: true},
			{Title: "Paid", Share: 18, Right: true},
			{Title: "Amount due", Share: 20, Right: true},
			{Title: "Status", Share: 19},
		},
		Total: []reportpdf.Cell{{Text: "Total"}, {Text: money(r.TotalPayments)}, {Text: money(r.AmountDue)}, {}},
	}
	for _, c := range r.Children {
		name := c.Name
		if c.HasLeft {
			name += " (left the class)"
		}
		table.Rows = append(table.Rows, []reportpdf.Cell{
			{Text: name}, {Text: money(c.PaidAmount)}, {Text: amountDue(c.Contribution)}, paymentStatus(c.PaidAmount, r.AmountPerChild),
		})
	}
	return table
}
