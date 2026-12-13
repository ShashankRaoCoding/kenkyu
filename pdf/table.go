package pdf

import (
	"fmt"
	"strings"
)

const (
	cellPad  = 5.0
	cellSize = 10.0
)

func isTableStart(lines []string, i int) bool {
	return i+1 < len(lines) && strings.Contains(lines[i], "|") &&
		strings.Contains(lines[i+1], "|") && tableDividerRE.MatchString(lines[i+1])
}

func tableCells(line string) []string {
	line = strings.ReplaceAll(strings.TrimSpace(line), `\|`, "\x00")
	line = strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|")
	cells := strings.Split(line, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(strings.ReplaceAll(cells[i], "\x00", "|"))
	}
	return cells
}

// table draws the pipe table starting at lines[start] and returns the index
// of the first line after it.
func (d *document) table(lines []string, start int) int {
	rows := [][]string{tableCells(lines[start])}
	aligns := tableCells(lines[start+1])
	end := start + 2
	for ; end < len(lines) && strings.Contains(lines[end], "|"); end++ {
		rows = append(rows, tableCells(lines[end]))
	}
	cols := len(rows[0])

	// Give each column its natural width, sharing out the page if too wide.
	widths := make([]float64, cols)
	for r, row := range rows {
		for c := 0; c < cols && c < len(row); c++ {
			w := 2 * cellPad
			for _, wd := range words(cellSpans(row[c], r), cellSize) {
				w += wd.space + runsWidth(wd.runs)
			}
			widths[c] = max(widths[c], w+0.5)
		}
	}
	total := 0.0
	for _, w := range widths {
		total += w
	}
	if total > textWidth {
		fair := textWidth / float64(cols)
		spare, wanted := textWidth, 0.0
		for _, w := range widths {
			if w <= fair {
				spare -= w
			} else {
				wanted += w
			}
		}
		total = 0
		for c, w := range widths {
			if w > fair {
				widths[c] = w * spare / wanted
			}
			total += widths[c]
		}
	}

	line := func(weight float64) {
		fmt.Fprintf(d.page(), "q %.2f w %.2f %.2f m %.2f %.2f l S Q\n", weight, margin, d.y, margin+total, d.y)
	}
	const leading = cellSize * leadingRate
	layout := func(r int) ([][][]word, float64) {
		cells := make([][][]word, cols)
		n := 1
		for c := 0; c < cols && c < len(rows[r]); c++ {
			inner := max(widths[c]-2*cellPad, cellSize)
			cells[c] = wrap(cellSpans(rows[r][c], r), cellSize, inner, inner)
			n = max(n, len(cells[c]))
		}
		return cells, float64(n)*leading + 6
	}
	draw := func(r int) {
		cells, height := layout(r)
		x := margin
		for c := range cells {
			for i, l := range cells[c] {
				free := widths[c] - 2*cellPad
				for _, w := range l {
					free -= runsWidth(w.runs) + w.space
				}
				offset := 0.0
				if c < len(aligns) && strings.HasSuffix(aligns[c], ":") {
					offset = max(free, 0)
					if strings.HasPrefix(aligns[c], ":") {
						offset /= 2
					}
				}
				drawLine(d.page(), l, x+cellPad+offset, d.y-3-cellSize-float64(i)*leading)
			}
			x += widths[c]
		}
		d.y -= height
	}

	_, head := layout(0)
	d.space(4)
	d.need(head + leading + 6)
	line(0.8)
	draw(0)
	line(0.5)
	for r := 1; r < len(rows); r++ {
		_, height := layout(r)
		if d.y-height < margin {
			line(0.8)
			d.newPage()
			line(0.8)
			draw(0)
			line(0.5)
		}
		draw(r)
	}
	line(0.8)
	d.y -= 10
	return end
}

func cellSpans(text string, row int) []span {
	if row == 0 {
		return parseInline(text, bold)
	}
	return parseInline(text, regular)
}
