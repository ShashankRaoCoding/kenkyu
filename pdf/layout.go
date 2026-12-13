package pdf

import (
	"bytes"
	"fmt"
	"io"
	"strings"
)

// style selects a font. bold and italic are bits, so the two combine.
type style uint8

const (
	regular style = 0
	bold    style = 1
	italic  style = 2
	mono    style = 4
)

// Font resource numbers are style+1 for Times, then these.
const (
	monoFont   = 5
	symbolFont = 6
)

var baseFonts = []string{"Times-Roman", "Times-Bold", "Times-Italic", "Times-BoldItalic", "Courier", "Symbol"}

type span struct {
	text  string
	style style
}

// run is text in one font at one size and baseline offset.
type run struct {
	bytes []byte
	font  int
	size  float64
	rise  float64
	width float64
}

type word struct {
	runs  []run
	space float64 // width of the space before the word
	font  int     // font of that space
}

type block struct {
	size          float64
	indent, right float64
	hanging       float64 // extra indent for every line after the first
	before, after float64
	marker        string // list bullet or number, set left of the indent
	keep          bool   // keep with the text that follows
	verbatim      bool   // keep spaces as typed
}

type document struct {
	pages []*bytes.Buffer
	y     float64 // top of the next line
}

func newDocument() *document {
	d := &document{}
	d.newPage()
	return d
}

func (d *document) newPage() {
	d.pages = append(d.pages, &bytes.Buffer{})
	d.y = pageHeight - margin
}

func (d *document) page() *bytes.Buffer { return d.pages[len(d.pages)-1] }

func (d *document) atTop() bool { return d.y >= pageHeight-margin }

// need starts a new page unless height still fits on this one.
func (d *document) need(height float64) {
	if d.y-height < margin && !d.atTop() {
		d.newPage()
	}
}

func (d *document) space(h float64) {
	if !d.atTop() {
		d.y -= h
	}
}

func (d *document) rule() {
	d.need(16)
	y := d.y - 6
	fmt.Fprintf(d.page(), "q 0.5 w %.2f %.2f m %.2f %.2f l S Q\n", margin, y, pageWidth-margin, y)
	d.y -= 16
}

func (d *document) paragraph(spans []span, b block) {
	d.space(b.before)
	width := textWidth - b.indent - b.right
	var lines [][]word
	if b.verbatim {
		lines = wrapVerbatim(spans, b.size, width)
	} else {
		lines = wrap(spans, b.size, width, width-b.hanging)
	}
	leading := b.size * leadingRate
	need := leading
	if b.keep {
		need = leading*float64(len(lines)) + b.after + 2*bodySize*leadingRate
	}
	d.need(need)
	for i, l := range lines {
		d.need(leading)
		x := margin + b.indent
		if i > 0 {
			x += b.hanging
		}
		base := d.y - b.size
		if i == 0 && b.marker != "" {
			m := encode(b.marker, regular, b.size)
			drawRuns(d.page(), m, x-6-runsWidth(m), base)
		}
		drawLine(d.page(), l, x, base)
		d.y -= leading
	}
	d.y -= b.after
}

// encode turns text into runs, switching to the Symbol font for Greek and
// maths and setting Unicode sub- and superscript digits as small digits.
func encode(s string, st style, size float64) []run {
	var out []run
	add := func(c byte, font int, w int16, sz, rise float64) {
		width := float64(w) * sz / 1000
		if n := len(out); n > 0 && out[n-1].font == font && out[n-1].size == sz && out[n-1].rise == rise {
			out[n-1].bytes = append(out[n-1].bytes, c)
			out[n-1].width += width
			return
		}
		out = append(out, run{bytes: []byte{c}, font: font, size: sz, rise: rise, width: width})
	}
	char := func(r rune, sz, rise float64) {
		c, ok := winAnsi(r)
		if !ok {
			if g, found := symbols[r]; found {
				add(g.code, symbolFont, g.width, sz, rise)
				return
			}
			c = '?'
		}
		if st&mono != 0 {
			add(c, monoFont, 600, sz, rise)
		} else {
			add(c, int(st&3)+1, timesWidths[st&3][c-32], sz, rise)
		}
	}
	for _, r := range s {
		switch {
		case r >= '₀' && r <= '₉':
			char('0'+r-'₀', size*0.7, -size*0.15)
		case r == '⁰' || (r >= '⁴' && r <= '⁹'):
			char('0'+r-'⁰', size*0.7, size*0.35)
		case r == '−': // minus
			char('–', size, 0)
		case r == '‐' || r == '‑': // Unicode hyphens
			char('-', size, 0)
		case r >= ' ' && r <= ' ', r == ' ', r == '\t':
			char(' ', size, 0)
		case r >= '​' && r <= '‏', r < ' ':
		default:
			char(r, size, 0)
		}
	}
	return out
}

// cp1252 is the part of WinAnsi that differs from Latin-1.
var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8a, '‹': 0x8b, 'Œ': 0x8c, 'Ž': 0x8e,
	'‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97,
	'˜': 0x98, '™': 0x99, 'š': 0x9a, '›': 0x9b, 'œ': 0x9c, 'ž': 0x9e, 'Ÿ': 0x9f,
}

func winAnsi(r rune) (byte, bool) {
	if (r >= 32 && r < 127) || (r >= 160 && r <= 255) {
		return byte(r), true
	}
	c, ok := cp1252[r]
	return c, ok
}

func runsWidth(runs []run) float64 {
	w := 0.0
	for _, r := range runs {
		w += r.width
	}
	return w
}

// words splits spans at spaces. A word may span several styles, as in a
// bold word followed by a plain full stop.
func words(spans []span, size float64) []word {
	var out []word
	var cur word
	flush := func() {
		if len(cur.runs) > 0 {
			out = append(out, cur)
			cur = word{}
		}
	}
	for _, s := range spans {
		for i, part := range strings.Split(strings.ReplaceAll(s.text, "\t", " "), " ") {
			if i > 0 {
				flush()
				sp := encode(" ", s.style, size)[0]
				cur.space, cur.font = sp.width, sp.font
			}
			cur.runs = append(cur.runs, encode(part, s.style, size)...)
		}
	}
	flush()
	return out
}

// wrap breaks spans into lines; the first may be wider than the rest.
func wrap(spans []span, size, first, rest float64) [][]word {
	var lines [][]word
	var line []word
	used, limit := 0.0, first
	next := func() {
		lines = append(lines, line)
		line, used, limit = nil, 0, rest
	}
	for _, w := range words(spans, size) {
		width := runsWidth(w.runs)
		if len(line) > 0 && used+w.space+width > limit {
			next()
		}
		// Break words longer than a line, such as URLs.
		for width > limit {
			head, tail := split(w, limit)
			line = []word{head}
			next()
			w, width = tail, runsWidth(tail.runs)
		}
		if len(line) > 0 {
			used += w.space
		}
		line = append(line, w)
		used += width
	}
	if len(line) > 0 {
		lines = append(lines, line)
	}
	return lines
}

// split cuts a word so that the head fits in limit.
func split(w word, limit float64) (head, tail word) {
	head.space, head.font = w.space, w.font
	used := 0.0
	for i, r := range w.runs {
		if used+r.width <= limit {
			head.runs = append(head.runs, r)
			used += r.width
			continue
		}
		each := r.width / float64(len(r.bytes))
		n := int((limit - used) / each)
		if len(head.runs) == 0 {
			n = max(n, 1)
		}
		if n > 0 {
			h := r
			h.bytes, h.width = r.bytes[:n], each*float64(n)
			head.runs = append(head.runs, h)
		}
		r.bytes, r.width = r.bytes[n:], each*float64(len(r.bytes)-n)
		tail.runs = append([]run{r}, w.runs[i+1:]...)
		return head, tail
	}
	return head, tail
}

func wrapVerbatim(spans []span, size, width float64) [][]word {
	var runs []run
	for _, s := range spans {
		runs = append(runs, encode(s.text, s.style, size)...)
	}
	w := word{runs: runs}
	var lines [][]word
	for runsWidth(w.runs) > width {
		head, tail := split(w, width)
		lines = append(lines, []word{head})
		w = tail
	}
	return append(lines, []word{w})
}

// drawLine writes a line, joining neighbouring words in the same font into
// one string so that the text stays searchable.
func drawLine(b *bytes.Buffer, line []word, x, y float64) {
	var runs []run
	for i, w := range line {
		if i > 0 {
			sp := run{bytes: []byte{' '}, font: w.font, width: w.space}
			if len(w.runs) > 0 {
				sp.size = w.runs[0].size
			}
			runs = append(runs, sp)
		}
		runs = append(runs, w.runs...)
	}
	var joined []run
	for _, r := range runs {
		if n := len(joined); n > 0 && joined[n-1].font == r.font && joined[n-1].size == r.size && joined[n-1].rise == r.rise {
			joined[n-1].bytes = append(append([]byte(nil), joined[n-1].bytes...), r.bytes...)
			joined[n-1].width += r.width
			continue
		}
		joined = append(joined, r)
	}
	drawRuns(b, joined, x, y)
}

var pdfEscaper = strings.NewReplacer("\\", "\\\\", "(", "\\(", ")", "\\)")

func drawRuns(b *bytes.Buffer, runs []run, x, y float64) {
	for _, r := range runs {
		fmt.Fprintf(b, "BT /F%d %.2f Tf 1 0 0 1 %.2f %.2f Tm (%s) Tj ET\n", r.font, r.size, x, y+r.rise, pdfEscaper.Replace(string(r.bytes)))
		x += r.width
	}
}

// write assembles the file, numbering the pages if there is more than one.
func (d *document) write(w io.Writer) error {
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	const catalogID, pagesID, firstFont = 1, 2, 3
	firstPage := firstFont + len(baseFonts)
	offsets := make([]int, firstPage+2*len(d.pages))
	writeObject := func(id int, body string) {
		offsets[id] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", id, body)
	}

	writeObject(catalogID, fmt.Sprintf("<</Type /Catalog /Pages %d 0 R>>", pagesID))
	kids := make([]string, len(d.pages))
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", firstPage+2*i)
	}
	writeObject(pagesID, fmt.Sprintf("<</Type /Pages /Kids [%s] /Count %d>>", strings.Join(kids, " "), len(d.pages)))

	var fonts strings.Builder
	for i, name := range baseFonts {
		encoding := " /Encoding /WinAnsiEncoding"
		if name == "Symbol" {
			encoding = ""
		}
		writeObject(firstFont+i, fmt.Sprintf("<</Type /Font /Subtype /Type1 /BaseFont /%s%s>>", name, encoding))
		fmt.Fprintf(&fonts, "/F%d %d 0 R ", i+1, firstFont+i)
	}

	for i, content := range d.pages {
		if len(d.pages) > 1 {
			n := encode(fmt.Sprint(i+1), regular, 10)
			drawRuns(content, n, (pageWidth-runsWidth(n))/2, margin/2)
		}
		id := firstPage + 2*i
		writeObject(id, fmt.Sprintf("<</Type /Page /Parent %d 0 R /MediaBox [0 0 %.0f %.0f] /Resources <</Font <<%s>>>> /Contents %d 0 R>>", pagesID, pageWidth, pageHeight, fonts.String(), id+1))
		writeObject(id+1, fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", content.Len(), content.String()))
	}

	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&pdf, "trailer\n<</Size %d /Root %d 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(offsets), catalogID, xref)

	_, err := w.Write(pdf.Bytes())
	return err
}
