// Package reportpdf renders SchoolMoney reports without accessing report data sources.
package reportpdf

import (
	"embed"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rockorager/go-uucode"
	"github.com/signintech/gopdf"
)

type Document struct {
	Kind, Title, Subtitle, GeneratedAt string
	Facts, Cards                       []Fact
	Note                               string
	Tables                             []Table
}

type Fact struct {
	Label, Value string
	SingleLine   bool // Fit the value to its column instead of wrapping it.
}

type Table struct {
	Title   string
	Empty   string
	Columns []Column
	Rows    [][]Cell
	Total   []Cell
}

type Column struct {
	Title string
	Share float64 // percentage of the table's inner width
	Right bool
	Wrap  bool // other columns fit on one line
}

type Cell struct {
	Text  string
	Style Style
}

type Style int

const (
	Plain Style = iota
	Positive
	Badge
	PositiveBadge
	WarningBadge
	NegativeBadge
)

//go:embed assets/Inter-Regular.ttf assets/Inter-SemiBold.ttf assets/LICENSE.txt assets/coins.png
var assets embed.FS

var (
	regular  = mustReadAsset("Inter-Regular.ttf")
	semibold = mustReadAsset("Inter-SemiBold.ttf")
	coins    = mustReadAsset("coins.png")
)

func mustReadAsset(name string) []byte {
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic(err)
	}
	return data
}

// Dimensions are in points on an A4 portrait page.
const (
	margin = 36
	width  = 595 - 2*margin
	right  = margin + width
	bottom = 768 // leave space above the footer
	small  = 9.2
	body   = 10.5
	normal = "Inter"
	strong = "Inter-SemiBold"
)

type color uint32

const (
	ink    color = 0x09090B
	muted  color = 0x71717A
	border color = 0xE4E4E7
	gray   color = 0xF4F4F5
	green  color = 0x16A34A
	mint   color = 0xF0FDF4
	amber  color = 0xB45309
	cream  color = 0xFFFBEB
	red    color = 0xB91C1C
	rose   color = 0xFEF2F2
	white  color = 0xFFFFFF
)

func (s Style) colors() (text, fill color, badge bool) {
	switch s {
	case Positive:
		return green, 0, false
	case Badge:
		return ink, gray, true
	case PositiveBadge:
		return green, mint, true
	case WarningBadge:
		return amber, cream, true
	case NegativeBadge:
		return red, rose, true
	default:
		return ink, 0, false
	}
}

func (c color) rgb() (uint8, uint8, uint8) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c)
}

type renderer struct {
	pdf gopdf.GoPdf
	y   float64
	err error
}

// Render buffers the entire document so the caller can still send an error on failure.
func Render(doc Document) ([]byte, error) {
	r := new(renderer)
	r.pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	if err := r.pdf.AddTTFFontData(normal, regular); err != nil {
		return nil, err
	}
	if err := r.pdf.AddTTFFontData(strong, semibold); err != nil {
		return nil, err
	}
	logo, err := gopdf.ImageHolderByBytes(coins)
	if err != nil {
		return nil, err
	}
	r.page()
	r.header(doc, logo)
	r.cards(doc.Cards)
	for _, table := range doc.Tables {
		r.table(table)
	}
	r.footers(doc.GeneratedAt)
	if r.err != nil {
		return nil, r.err
	}
	return r.pdf.GetBytesPdfReturnErr()
}

func (r *renderer) page() {
	r.pdf.AddPage()
	r.pdf.SetLineWidth(0.75)
	r.y = margin
}

func (r *renderer) header(doc Document, logo gopdf.ImageHolder) {
	r.box(margin, 37, 24, 24, 5, green, green)
	r.check(r.pdf.ImageByHolder(logo, margin+5, 42, &gopdf.Rect{W: 14, H: 14}))
	r.text("SchoolMoney", margin+30, 54, strong, 13, ink)
	r.rightText(doc.Kind, right, 47, normal, body, ink)
	r.rightText("Generated "+doc.GeneratedAt, right, 60, normal, small, muted)
	r.rule(75)

	r.y = 90
	r.paragraph(doc.Title, strong, 18, 22, ink)
	r.y += 6
	r.paragraph(doc.Subtitle, normal, body, 14, muted)
	r.y += 31
	r.facts(doc.Facts, doc.Note)
}

func (r *renderer) facts(facts []Fact, note string) {
	if len(facts) == 0 {
		return
	}
	const spacing = 15
	w := (width + 18) / float64(len(facts))
	values := make([][]string, len(facts))
	maxLines := 1
	for i, fact := range facts {
		if fact.SingleLine {
			values[i] = []string{fact.Value}
			continue
		}
		values[i] = r.wrap(fact.Value, normal, body, w-18)
		maxLines = max(maxLines, len(values[i]))
	}
	// Reserve room for the note below the last line of the tallest fact.
	const noteSpace = 18
	const pageLines = (bottom - margin - 12 - noteSpace) / spacing
	for start := 0; start < maxLines; start += pageLines {
		end := min(start+pageLines, maxLines)
		height := float64(end-start) * spacing
		if r.y+height+noteSpace > bottom {
			r.page()
			r.y += 12
		}
		for i, lines := range values {
			if start >= len(lines) && start != 0 {
				continue
			}
			x := margin + float64(i)*w
			r.text(facts[i].Label, x, r.y, normal, small, muted)
			for j, line := range lines[start:min(end, len(lines))] {
				size := r.fit(line, normal, body, w-18)
				r.text(line, x, r.y+spacing*float64(j+1), normal, size, ink)
			}
		}
		r.y += height
	}
	if note != "" {
		r.y += noteSpace
		r.text(note, margin, r.y, normal, small, muted)
	}
	r.y += 22
}

// A symbol such as ↔ is text by default. Replace only emoji, keeping each
// sequence together so a keycap or a joined emoji becomes a single space.
func replaceEmoji(s string) string {
	var text strings.Builder
	text.Grow(len(s))
	it := uucode.NewGraphemeIterator(s)
	for g, ok := it.Next(); ok; g, ok = it.Next() {
		cluster := s[g.Start:g.End]
		base, n := utf8.DecodeRuneInString(cluster)
		switch {
		case cluster[n:] == "\uFE0E": // Explicit text presentation.
			text.WriteString(cluster[:n])
		case uucode.IsEmojiPresentation(base) || isEmojiSequence(base, cluster[n:]):
			text.WriteByte(' ')
		default:
			text.WriteString(cluster)
		}
	}
	return text.String()
}

func isEmojiSequence(base rune, suffix string) bool {
	if suffix == "" {
		return false
	}
	next, _ := utf8.DecodeRuneInString(suffix)
	if next == '\uFE0F' || next == '\u20E3' { // Emoji presentation or keycap.
		return uucode.IsEmojiVariationBase(base)
	}
	// A text-default pictograph can also start a joined or skin-tone sequence.
	return uucode.IsExtendedPictographic(base) && (next == '\u200D' || uucode.IsEmojiPresentation(next))
}

func (r *renderer) wrap(s, font string, size, w float64) []string {
	// Layout controls line breaks, including for pasted multi-line names and goals.
	s = strings.Join(strings.Fields(replaceEmoji(s)), " ")
	if s == "" {
		return nil
	}
	r.check(r.pdf.SetFont(font, "", size))
	lines, err := r.pdf.SplitTextWithWordWrap(s, w)
	r.check(err)
	return lines
}

func (r *renderer) paragraph(s, font string, size, spacing float64, c color) {
	for _, line := range r.wrap(s, font, size, width) {
		if r.y+spacing > bottom {
			r.page()
		}
		r.y += spacing
		r.text(line, margin, r.y, font, size, c)
	}
}

func (r *renderer) cards(cards []Fact) {
	if len(cards) == 0 {
		return
	}
	const gap = 12
	w := (width+gap)/float64(len(cards)) - gap
	labels := make([][]string, len(cards))
	// Use a common baseline and font size for all the values in a row.
	lines, size := 1, 16.0
	for i, card := range cards {
		labels[i] = r.wrap(card.Label, normal, small, w-24)
		lines = max(lines, len(labels[i]))
		size = min(size, r.fit(card.Value, strong, 16, w-24))
	}
	h := 59 + 12*float64(lines-1)
	if r.y+h > bottom {
		r.page()
	}
	for i, card := range cards {
		x := margin + float64(i)*(w+gap)
		fill, stroke := white, border
		if i == len(cards)-1 {
			fill, stroke = mint, green
		}
		r.box(x, r.y, w, h, 6, fill, stroke)
		for j, label := range labels[i] {
			r.text(label, x+12, r.y+21+12*float64(j), normal, small, muted)
		}
		r.text(card.Value, x+12, r.y+h-18, strong, size, ink)
	}
	r.y += h
}

func (r *renderer) fit(s, font string, size, w float64) float64 {
	if measured := r.measure(s, font, size); measured > w {
		return size * w / measured
	}
	return size
}

func (r *renderer) footers(generatedAt string) {
	pages := r.pdf.GetNumberOfPages()
	for i := 1; i <= pages; i++ {
		r.check(r.pdf.SetPage(i))
		r.rule(786)
		r.text("SchoolMoney · generated automatically. Data as of "+generatedAt+".", margin, 805, normal, small, muted)
		r.rightText(fmt.Sprintf("Page %d of %d", i, pages), right, 805, normal, small, muted)
	}
}

// Keep the first drawing error for Render, including errors from text measurement.
func (r *renderer) check(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *renderer) measure(s, font string, size float64) float64 {
	r.check(r.pdf.SetFont(font, "", size))
	w, err := r.pdf.MeasureTextWidth(s)
	r.check(err)
	return w
}

func (r *renderer) text(s string, x, y float64, font string, size float64, c color) {
	if r.err != nil || s == "" {
		return
	}
	r.check(r.pdf.SetFont(font, "", size))
	r.pdf.SetTextColor(c.rgb())
	r.pdf.SetXY(x, y)
	r.check(r.pdf.Text(s))
}

func (r *renderer) rightText(s string, x, y float64, font string, size float64, c color) {
	r.text(s, x-r.measure(s, font, size), y, font, size, c)
}

func (r *renderer) rule(y float64) {
	r.pdf.SetStrokeColor(border.rgb())
	r.pdf.Line(margin, y, right, y)
}

func (r *renderer) box(x, y, w, h, radius float64, fill, stroke color) {
	r.pdf.SetFillColor(fill.rgb())
	r.pdf.SetStrokeColor(stroke.rgb())
	r.check(r.pdf.Rectangle(x, y, x+w, y+h, "DF", radius, 6))
}
