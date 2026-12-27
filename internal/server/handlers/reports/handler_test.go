package reports

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"school-money-posix/backend/internal/database/report"
	"school-money-posix/backend/internal/model"
	"school-money-posix/backend/internal/reportpdf"
	"school-money-posix/backend/internal/server/cookies"
	"school-money-posix/backend/internal/server/middleware"
	"school-money-posix/backend/internal/util"

	"github.com/gin-gonic/gin"
	"github.com/ledongthuc/pdf"
	"gorm.io/gorm"
)

var generated = time.Date(2026, 12, 8, 9, 15, 0, 0, time.UTC)

type fakeStore struct {
	reportStore
	data       *report.ClassReport
	fundraiser *report.FundraiserReport
	child      *report.ChildReport
	err        error
}

func lookupReport[T any](id, userID int64, now time.Time, data *T, err error) (*T, error) {
	if id != 3 || userID != 7 || !now.Equal(generated) {
		return nil, gorm.ErrRecordNotFound
	}
	return data, err
}

func (s fakeStore) Class(_ context.Context, id, userID int64, now time.Time) (*report.ClassReport, error) {
	return lookupReport(id, userID, now, s.data, s.err)
}

func (s fakeStore) Fundraiser(_ context.Context, id, userID int64, now time.Time) (*report.FundraiserReport, error) {
	return lookupReport(id, userID, now, s.fundraiser, s.err)
}

func (s fakeStore) Child(_ context.Context, id, userID int64, now time.Time) (*report.ChildReport, error) {
	return lookupReport(id, userID, now, s.child, s.err)
}

func (s fakeStore) IsBlocked(_ context.Context, id int64) (bool, error) {
	return id == 8, nil
}

func testHandler(store fakeStore) *Handler {
	return NewHandler(store, func() time.Time { return generated })
}

func download(t *testing.T, data *report.ClassReport) *httptest.ResponseRecorder {
	t.Helper()
	return requestReport(t, testHandler(fakeStore{data: data}), "classes", "3", 7)
}

func requestReport(t *testing.T, h *Handler, path, id string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	jwt := util.NewJWTManager([]byte("test-secret-of-at-least-32-bytes-long"), time.Minute)
	router := gin.New()
	h.RegisterRoutes(router.Group("/", middleware.Auth(jwt), middleware.NotBlocked(fakeStore{})))
	req := httptest.NewRequest(http.MethodGet, "/"+path+"/"+id+"/report", nil)
	if userID != 0 {
		token, err := jwt.Generate(userID, model.RoleUser)
		if err != nil {
			t.Fatal(err)
		}
		if userID == -1 {
			token = "invalid"
		}
		req.AddCookie(&http.Cookie{Name: cookies.AccessToken, Value: token})
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestReportErrorsAreJSONWithoutAttachment(t *testing.T) {
	for path, kind := range map[string]string{"classes": "class", "children": "child", "fundraisers": "fundraiser"} {
		t.Run(path, func(t *testing.T) {
			for _, tc := range []struct {
				name, id string
				user     int64
				err      error
				status   int
				message  string
			}{
				{"missing session", "3", 0, nil, 401, "missing access token"},
				{"invalid session", "3", -1, nil, 401, "invalid access token"},
				{"blocked", "99", 8, nil, 403, "account is blocked"},
				{"unknown", "99", 7, nil, 404, kind + " not found"},
				{"invalid id", "abc", 7, nil, 404, kind + " not found"},
				{"no access", "3", 9, nil, 404, kind + " not found"},
				{"data failure", "3", 7, errors.New("unavailable"), 500, "internal server error"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					h := testHandler(fakeStore{err: tc.err})
					checkReportError(t, requestReport(t, h, path, tc.id, tc.user), tc.status, tc.message)
				})
			}

			t.Run("PDF generation failure", func(t *testing.T) {
				h := testHandler(fakeStore{data: class3B(t), child: &report.ChildReport{}, fundraiser: &report.FundraiserReport{}})
				h.render = func(reportpdf.Document) ([]byte, error) {
					return []byte("%PDF-partial"), errors.New("render failed")
				}
				checkReportError(t, requestReport(t, h, path, "3", 7), 500, "internal server error")
			})
		})
	}
}

func checkReportError(t *testing.T, rec *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	if rec.Code != status || rec.Body.String() != `{"error":"`+message+`"}` ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") || rec.Header().Get("Content-Disposition") != "" {
		t.Fatalf("got %d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
}

func readPDF(t *testing.T, rec *httptest.ResponseRecorder, filename string) []string {
	t.Helper()
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("got %d %v, want PDF attachment", rec.Code, rec.Header())
	}
	disposition, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != filename {
		t.Fatalf("attachment = %v, %v, want %q", rec.Header(), err, filename)
	}
	reader, err := pdf.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	pages := make([]string, reader.NumPage())
	for i := range pages {
		pages[i], err = reader.Page(i + 1).GetPlainText(nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	return pages
}

func class3B(t *testing.T) *report.ClassReport {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, zone) }
	return &report.ClassReport{
		Name: "3B", School: "Szkoła Podstawowa nr 12 w Łodzi", Treasurer: "Anna Kowalska", ChildrenCount: 24,
		PeriodStart: day(9, 1), GeneratedAt: generated.In(zone),
		TotalPayments: 289500, TotalPayouts: 252000, Balance: 37500,
		Fundraisers: []report.ClassFundraiser{
			{Goal: "Teatr „Pinokio” – grudzień", StartDate: day(12, 1), EndDate: day(12, 15), AmountPerChild: 4000, PaidInFullCount: 18, ChildrenCount: 24, CollectedAmount: 72000},
			{Goal: "Prezent świąteczny dla pani Ewy", StartDate: day(11, 25), EndDate: day(12, 10), AmountPerChild: 1500, PaidInFullCount: 9, ChildrenCount: 24, CollectedAmount: 13500},
			{Goal: "Wycieczka do ZOO", StartDate: day(9, 1), EndDate: day(9, 30), AmountPerChild: 8500, PaidInFullCount: 24, ChildrenCount: 24, CollectedAmount: 204000, Closed: true},
		},
		Operations: []report.Operation{
			{At: day(12, 5), Description: "Payout: Teatr Lalek Arlekin · Teatr „Pinokio” – grudzień", Amount: -48000},
			{At: day(12, 4), Description: "Payment for Maja Wiśniewska · Teatr „Pinokio” – grudzień", Amount: 2000},
			{At: day(12, 3), Description: "Payment for Zosia Kowalska · Teatr „Pinokio” – grudzień", Amount: 4000},
			{At: day(12, 2), Description: "Payment for Antek Nowak · Teatr „Pinokio” – grudzień", Amount: 4000},
			{At: day(9, 30), Description: "Payout: Wycieczka do ZOO · Wycieczka do ZOO", Amount: -204000},
		},
	}
}

func TestClassReportPDF(t *testing.T) {
	rec := download(t, class3B(t))
	pages := readPDF(t, rec, "class-report-3B-2026-12-08.pdf")
	if len(pages) != 1 {
		t.Fatalf("got %d pages, want one", len(pages))
	}
	text := strings.Join(strings.Fields(pages[0]), " ")
	for _, want := range []string{
		"SchoolMoney", "Class report", "Generated 08.12.2026, 10:15", "Report of class 3B",
		"Szkoła Podstawowa nr 12 w Łodzi · school year 2026/2027", "Report period 01.09.2026 – 08.12.2026",
		"Treasurer Anna Kowalska", "Children in class 24", "Total payments 2 895,00 zł", "Total payouts 2 520,00 zł",
		"Fundraiser accounts balance 375,00 zł", "Class fundraisers Fundraiser Dates Amount Paid Collected Status",
		"Teatr „Pinokio” – grudzień 01.12–15.12.2026 40,00 zł 18/24 720,00 zł Active",
		"Prezent świąteczny dla pani Ewy 25.11–10.12.2026 15,00 zł 9/24 135,00 zł Active",
		"Wycieczka do ZOO 01.09–30.09.2026 85,00 zł 24/24 2 040,00 zł Closed", "Total 2 895,00 zł",
		"Recent operations Date Description Amount", "05.12.2026 Payout: Teatr Lalek Arlekin · Teatr „Pinokio” – grudzień −480,00 zł",
		"04.12.2026 Payment for Maja Wiśniewska · Teatr „Pinokio” – grudzień +20,00 zł",
		"SchoolMoney · generated automatically. Data as of 08.12.2026, 10:15.", "Page 1 of 1",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in PDF: %s", want, pages[0])
		}
	}
	if strings.Contains(text, "Closing refunds") || strings.Contains(text, "before 1 September") {
		t.Fatalf("unexpected refund card or period note: %s", text)
	}
}

func TestEmptyClassStillHasAReport(t *testing.T) {
	data := class3B(t)
	data.ChildrenCount = 0
	data.TotalPayments, data.TotalPayouts, data.Balance = 0, 0, 0
	data.Fundraisers, data.Operations = nil, nil
	rec := download(t, data)
	pages := readPDF(t, rec, "class-report-3B-2026-12-08.pdf")
	if len(pages) != 1 || !strings.Contains(pages[0], "No fundraisers in this class yet.") || !strings.Contains(pages[0], "No operations yet.") {
		t.Fatalf("want both empty tables on one page, got %v", pages)
	}
}

func TestClassNameIsSafeInTheAttachmentAndReadableInTheReport(t *testing.T) {
	data := class3B(t)
	data.Name = "Łódź 3\"B/🍀\\A\n" + strings.Repeat("Ż", 60)
	rec := download(t, data)
	pages := readPDF(t, rec, "class-report-Łódź-3-B-🍀-A-"+strings.Repeat("Ż", 37)+"-2026-12-08.pdf")
	text := strings.Join(pages, "")
	if !strings.Contains(text, "Łódź 3\"B/ \\A") || strings.Contains(text, "🍀") || strings.Count(text, "Ż") != 60 {
		t.Fatalf("want full Polish name with a space for the emoji: %s", text)
	}
}

func TestClassReportReplacesEmojiWithSpacesBeforeWrapping(t *testing.T) {
	data := class3B(t)
	data.Name = "3❤️B"
	data.Treasurer = "Łukasz☀️Żak"
	data.Fundraisers[0].Goal = "Teatr™1️⃣nr 12"
	data.Operations[0].Description = "Payout: Bilet👩🏽‍🏫nr 12 · Teatr"
	pages := readPDF(t, download(t, data), "class-report-3❤️B-2026-12-08.pdf")
	text := strings.Join(pages, "\n")
	for _, want := range []string{"Report of class 3 B", "Łukasz Żak", "Teatr™ nr 12", "Payout: Bilet nr 12 · Teatr"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in PDF: %s", want, text)
		}
	}
}

func TestClassReportKeepsTextSymbolsDistinctFromEmoji(t *testing.T) {
	data := class3B(t)
	data.Fundraisers[0].Goal = "Łódź ↔ Kraków"
	data.Fundraisers[1].Goal = "Autobus⁉ Bilet‼"
	data.Operations[0].Description = "Payout: Bilet↔\uFE0EŁódź · Teatr™"
	data.Operations[1].Description = "Return: A↔\uFE0FB⁉\uFE0FC‼\uFE0FD"
	data.Operations[2].Description = "Payment for A☝🏽B❤\u200D🔥C1\u20E3D · Teatr"
	pages := readPDF(t, download(t, data), "class-report-3B-2026-12-08.pdf")
	text := strings.Join(pages, "\n")
	for _, want := range []string{
		"Łódź ↔ Kraków", "Autobus⁉ Bilet‼", "Payout: Bilet↔Łódź · Teatr™",
		"Return: A B C D", "Payment for A B C D · Teatr",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in PDF", want)
		}
	}
}

func TestLongClassReportKeepsAllRowsWithHeadingsAndTheTotal(t *testing.T) {
	data := class3B(t)
	data.HasEarlierActivity = true
	data.TotalPayments, data.TotalPayouts, data.ClosingRefunds, data.Balance = 400000000, 150000000, 10000000, 240000000
	data.Treasurer = "Małgorzata Zofia Aleksandra Kowalska-Wiśniewska"
	data.Fundraisers = nil
	for i := 1; i <= 40; i++ {
		data.Fundraisers = append(data.Fundraisers, report.ClassFundraiser{
			Goal:      fmt.Sprintf("Zbiórka %02d · %s", i, strings.Repeat("Ź", 70)),
			StartDate: time.Date(2025, 12, 30, 0, 0, 0, 0, time.UTC), EndDate: data.PeriodStart,
			AmountPerChild: 1000000, CollectedAmount: 10000000, PaidInFullCount: 10, ChildrenCount: 10, Closed: i == 1,
		})
	}
	data.Operations = []report.Operation{
		{At: generated, Description: "Closing refunds · Zbiórka 01", Amount: -10000000},
		{At: time.Date(2026, 8, 31, 22, 0, 0, 0, time.UTC), Description: "Return: Bilety · Zbiórka 02", Amount: 1001},
	}
	rec := download(t, data)
	pages := readPDF(t, rec, "class-report-3B-2026-12-08.pdf")
	if len(pages) < 2 {
		t.Fatal("expected several pages")
	}
	for i, page := range pages {
		footer := fmt.Sprintf("Page %d of %d", i+1, len(pages))
		if !strings.Contains(page, footer) || !strings.Contains(page, "Data as of 08.12.2026, 10:15.") {
			t.Fatalf("missing footer %q", footer)
		}
		if strings.Contains(page, "30.12.2025") && !strings.Contains(strings.Join(strings.Fields(page), " "), "Fundraiser Dates Amount Paid Collected Status") {
			t.Fatalf("page %d has rows without headings", i+1)
		}
		if strings.Contains(page, "\nTotal\n") && !strings.Contains(page, "Zbiórka 40 ·") {
			t.Fatalf("total orphaned on page %d", i+1)
		}
	}
	text := strings.Join(pages, "\n")
	for i := 1; i <= 40; i++ {
		if strings.Count(text, fmt.Sprintf("Zbiórka %02d ·", i)) != 1 {
			t.Fatalf("row %d missing or repeated", i)
		}
	}
	if strings.Count(text, "Ź") != 2800 || strings.Count(text, "30.12.2025–01.09.2026") != 40 || strings.Count(text, "100\u00a0000,00\u00a0zł") != 42 {
		t.Fatal("lost text or split dates or amounts")
	}
	if strings.Count(text, "Totals include activity before 1 September for the fundraisers shown.") != 1 {
		t.Fatal("expected one note under the facts")
	}
	flat := strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"Total payments 4 000 000,00 zł", "Total payouts 1 500 000,00 zł",
		"Closing refunds 100 000,00 zł", "Fundraiser accounts balance 2 400 000,00 zł",
		"Total 4 000 000,00 zł", "Closing refunds · Zbiórka 01 −100 000,00 zł", "01.09.2026 Return: Bilety · Zbiórka 02 +10,01 zł",
	} {
		if !strings.Contains(flat, want) {
			t.Fatalf("missing %q", want)
		}
	}
}

func TestVeryLongValuesContinueOnNumberedPages(t *testing.T) {
	data := class3B(t)
	data.Treasurer = strings.Repeat("Ś", 2200)
	data.HasEarlierActivity = true
	data.Fundraisers[2].Goal = "Bilet" + strings.Repeat("\n", 90) + "Zoo"
	data.Operations = []report.Operation{
		{At: generated, Description: "Payment for " + strings.Repeat("Ą", 4800) + " Nowak · Bilet Zoo", Amount: 1234},
	}
	rec := download(t, data)
	pages := readPDF(t, rec, "class-report-3B-2026-12-08.pdf")
	var peoplePages, operationPages int
	for i, page := range pages {
		if strings.Contains(page, "Ś") {
			peoplePages++
		}
		if strings.Contains(page, "Ą") {
			operationPages++
			if !strings.Contains(strings.Join(strings.Fields(page), " "), "Date Description Amount") {
				t.Fatalf("operation missing column headings on page %d", i+1)
			}
		}
		body, _, footer := strings.Cut(page, "SchoolMoney · generated automatically.")
		if !footer || strings.TrimSpace(body) == "" {
			t.Fatalf("blank page or missing footer on page %d", i+1)
		}
	}
	text := strings.Join(pages, " ")
	if peoplePages < 2 || strings.Count(text, "Ś") != 2200 || strings.Count(text, "Totals include activity") != 1 {
		t.Errorf("long facts and period note did not continue across pages")
	}
	if operationPages < 2 || strings.Count(text, "Ą") != 4800 || strings.Count(text, "+12,34\u00a0zł") != 1 {
		t.Errorf("long operation did not continue across pages with a single amount")
	}
	if !strings.Contains(strings.Join(strings.Fields(text), " "), "Bilet Zoo 01.09–30.09.2026") {
		t.Error("lost the final fundraiser")
	}
}
