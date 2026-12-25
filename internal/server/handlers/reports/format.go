package reports

import (
	"fmt"
	"strconv"
	"time"

	"school-money-posix/backend/internal/database/report"
	fundraisermodel "school-money-posix/backend/internal/model/fundraiser"
	"school-money-posix/backend/internal/reportpdf"
)

const date = "02.01.2006"

type formattedPeriod struct {
	schoolYear string
	fact       reportpdf.Fact
	note       string
}

func formatPeriod(start, end time.Time, hasEarlierActivity bool) formattedPeriod {
	period := formattedPeriod{
		schoolYear: fmt.Sprintf("school year %d/%d", start.Year(), start.Year()+1),
		fact:       reportpdf.Fact{Label: "Report period", Value: start.Format(date) + " – " + end.Format(date)},
	}
	if hasEarlierActivity {
		period.note = "Totals include activity before 1 September for the fundraisers shown."
	}
	return period
}

// Keep the total last so the PDF highlights it even when there are closing refunds.
func addReportTotal(doc *reportpdf.Document, closingRefunds int64, label string, amount int64) {
	if closingRefunds > 0 {
		doc.Cards = append(doc.Cards, reportpdf.Fact{Label: "Closing refunds", Value: money(closingRefunds)})
	}
	doc.Cards = append(doc.Cards, reportpdf.Fact{Label: label, Value: money(amount)})
}

func amountDue(c report.Contribution) string {
	if !c.Payable {
		return "—"
	}
	return money(c.AmountDue)
}

func paymentStatus(paid, price int64) reportpdf.Cell {
	switch fundraisermodel.PaymentStatusFor(paid, price) {
	case fundraisermodel.PaymentStatusPaid:
		return reportpdf.Cell{Text: "Paid", Style: reportpdf.PositiveBadge}
	case fundraisermodel.PaymentStatusPartial:
		return reportpdf.Cell{Text: "Partially paid", Style: reportpdf.WarningBadge}
	default:
		return reportpdf.Cell{Text: "Unpaid", Style: reportpdf.NegativeBadge}
	}
}

func operationsTable(title string, operations []report.Operation, zone *time.Location) reportpdf.Table {
	table := reportpdf.Table{
		Title: title,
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
