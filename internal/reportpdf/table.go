package reportpdf

const (
	padding       = 12
	gutter        = 10
	tableGap      = 20
	titleHeight   = 26
	headingHeight = 25
	rowHeight     = 31
	totalHeight   = 34
	lineHeight    = 12
)

func (r *renderer) table(t Table) {
	if len(t.Rows) == 0 {
		top := r.heading(t, rowHeight)
		r.rule(r.y)
		r.text(t.Empty, margin+padding, r.y+19, normal, small, muted)
		r.y += rowHeight
		r.outline(top)
		return
	}

	var top float64
	rows := r.layoutRows(t)
	for i, row := range rows {
		needed := row.height
		if i == len(rows)-1 && len(t.Total) > 0 {
			needed += totalHeight
		}
		if i == 0 {
			top = r.heading(t, needed)
		} else if r.y+needed > bottom {
			r.outline(top)
			r.page()
			top = r.heading(t, needed)
		}
		r.row(t.Columns, row, normal, small)
	}
	if len(t.Total) > 0 {
		r.shade(totalHeight, false)
		r.row(t.Columns, tableRow{cells: t.Total, height: totalHeight}, strong, body)
	}
	r.outline(top)
}

func (r *renderer) heading(t Table, firstRowHeight float64) float64 {
	if r.y != margin {
		r.y += tableGap
		if r.y+titleHeight+headingHeight+firstRowHeight > bottom {
			r.page()
		}
	}
	r.text(t.Title, margin, r.y+12, normal, 12.5, ink)
	r.y += titleHeight
	top := r.y
	r.shade(headingHeight, true)
	x := float64(margin + padding)
	for _, col := range t.Columns {
		w := col.width()
		if col.Right {
			r.rightText(col.Title, x+w, r.y+16, normal, small, muted)
		} else {
			r.text(col.Title, x, r.y+16, normal, small, muted)
		}
		x += w + gutter
	}
	r.y += headingHeight
	return top
}

func (r *renderer) outline(top float64) {
	r.pdf.SetStrokeColor(border.rgb())
	r.check(r.pdf.Rectangle(margin, top, right, r.y, "D", 6, 6))
}

func (col Column) width() float64 {
	return (width-2*padding+gutter)*col.Share/100 - gutter
}

// Square off the edge facing the body of the table.
func (r *renderer) shade(h float64, top bool) {
	r.pdf.SetFillColor(gray.rgb())
	r.check(r.pdf.Rectangle(margin, r.y, right, r.y+h, "F", 6, 6))
	y := r.y
	if top {
		y += h / 2
	}
	r.pdf.RectFromUpperLeftWithStyle(margin, y, width, h/2, "F")
}

type tableRow struct {
	cells  []Cell
	lines  [][]string
	height float64
}

func (r *renderer) layoutRows(t Table) []tableRow {
	// Even a single very long description can exceed a page. Continue just
	// the wrapped columns so dates, amounts and badges are printed once.
	const maxLines = 1 + (bottom-margin-titleHeight-headingHeight-totalHeight-rowHeight)/lineHeight
	var rows []tableRow
	for _, cells := range t.Rows {
		lines := make([][]string, len(cells))
		n := 1
		height := float64(rowHeight)
		for i, cell := range cells {
			if cell.Style.isBadge() {
				height = 34
			} else if t.Columns[i].Wrap {
				lines[i] = r.wrap(cell.Text, normal, small, t.Columns[i].width())
				n = max(n, len(lines[i]))
			}
		}
		for start := 0; start < n; start += maxLines {
			part := tableRow{cells: cells, lines: make([][]string, len(cells))}
			if start > 0 {
				part.cells = make([]Cell, len(cells))
			}
			end := min(start+maxLines, n)
			for i, wrapped := range lines {
				if len(wrapped) > start {
					part.lines[i] = wrapped[start:min(end, len(wrapped))]
				}
			}
			part.height = max(height, rowHeight+float64(end-start-1)*lineHeight)
			rows = append(rows, part)
		}
	}
	return rows
}

func (r *renderer) row(cols []Column, row tableRow, font string, size float64) {
	r.rule(r.y)
	h, lines := row.height, row.lines
	x := float64(margin + padding)
	y := r.y + h/2 + size/3
	for i, cell := range row.cells {
		col := cols[i]
		fg := ink
		if cell.Style == Positive {
			fg = green
		}
		switch {
		case cell.Style.isBadge():
			fill := gray
			switch cell.Style {
			case PositiveBadge:
				fg, fill = green, mint
			case WarningBadge:
				fg, fill = amber, cream
			case NegativeBadge:
				fg, fill = red, rose
			}
			w := r.measure(cell.Text, font, size) + 16
			r.box(x, r.y+(h-14)/2, w, 14, 7, fill, fill)
			r.text(cell.Text, x+8, y, font, size, fg)
		case lines != nil && col.Wrap:
			start := y - float64(len(lines[i])-1)*lineHeight/2
			for j, line := range lines[i] {
				r.text(line, x, start+float64(j)*lineHeight, font, size, fg)
			}
		case col.Right:
			r.rightText(cell.Text, x+col.width(), y, font, r.fit(cell.Text, font, size, col.width()), fg)
		default:
			r.text(cell.Text, x, y, font, r.fit(cell.Text, font, size, col.width()), fg)
		}
		x += col.width() + gutter
	}
	r.y += h
}
