package docx

// Converting a Word document into a Write draft: Markdown with headings,
// lists, quotes, bold and italics, and Pandoc-style citations, [@Smith2020].

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Resolver gives the library citekey for a cited work, if exactly one
// paper matches it.
type Resolver func(Item) (citekey string, ok bool)

// MarkdownReport says how the citations in a converted document fared.
type MarkdownReport struct {
	Title     string   // text of the first paragraph in the Title style, if any
	Citations int      // citations found (fields, content controls, typed author–year)
	Linked    int      // turned into [@key]
	Kept      []string // left as typed text because a cited work is not in the library
}

// ToMarkdown converts the .docx in r to Markdown. Each citation whose works
// all resolve becomes [@key; @key]; any other citation keeps its text as it
// appears in the document. The reference list and any table of contents are
// left out, because Write builds its own reference list.
func ToMarkdown(r io.ReaderAt, size int64, resolve Resolver) (string, MarkdownReport, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return "", MarkdownReport{}, fmt.Errorf("not a .docx (zip) file: %w", err)
	}
	var paras []para
	styles := map[string]style{}
	numbering := map[string]map[int]bool{}
	found := false
	for _, f := range zr.File {
		switch f.Name {
		case "word/document.xml":
			found = true
			err = withFile(f, func(rd io.Reader) (e error) { paras, e = paragraphs(rd); return })
		case "word/styles.xml":
			err = withFile(f, func(rd io.Reader) (e error) { styles, e = readStyles(rd); return })
		case "word/numbering.xml":
			err = withFile(f, func(rd io.Reader) (e error) { numbering, e = readNumbering(rd); return })
		}
		if err != nil {
			return "", MarkdownReport{}, fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	if !found {
		return "", MarkdownReport{}, fmt.Errorf("word/document.xml not found")
	}
	c := converter{styles: styles, numbering: numbering, resolve: resolve, kept: map[string]bool{}}
	md := c.document(paras)
	return md, c.rep, nil
}

func withFile(f *zip.File, fn func(io.Reader) error) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return fn(rc)
}

// ---------- styles.xml and numbering.xml ----------

type style struct {
	name             string // lower case, e.g. "heading 2", "title", "list bullet"
	basedOn          string
	outline          int // -1 when unset
	bold, italic     bool
	boldSet, italSet bool
}

func readStyles(r io.Reader) (map[string]style, error) {
	dec := xml.NewDecoder(r)
	out := map[string]style{}
	var cur *style
	var id string
	inPPr := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "style":
				cur, id = &style{outline: -1}, attr(t, "styleId")
			case "name":
				if cur != nil {
					cur.name = strings.ToLower(attr(t, "val"))
				}
			case "basedOn":
				if cur != nil {
					cur.basedOn = attr(t, "val")
				}
			case "pPr":
				inPPr = true
			case "outlineLvl":
				if cur != nil && inPPr {
					if n, err := strconv.Atoi(attr(t, "val")); err == nil {
						cur.outline = n
					}
				}
			case "b":
				if cur != nil && !inPPr {
					cur.bold, cur.boldSet = attr(t, "val") != "0" && attr(t, "val") != "false", true
				}
			case "i":
				if cur != nil && !inPPr {
					cur.italic, cur.italSet = attr(t, "val") != "0" && attr(t, "val") != "false", true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "style":
				if cur != nil && id != "" {
					out[id] = *cur
				}
				cur = nil
			case "pPr":
				inPPr = false
			}
		}
	}
}

// readNumbering maps each list (numId) and level to whether it is numbered
// (true) or bulleted (false).
func readNumbering(r io.Reader) (map[string]map[int]bool, error) {
	dec := xml.NewDecoder(r)
	abstract := map[string]map[int]bool{} // abstractNumId -> level -> numbered
	numToAbs := map[string]string{}
	var absID, numID string
	lvl := -1
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "abstractNum":
				absID = attr(t, "abstractNumId")
				abstract[absID] = map[int]bool{}
			case "lvl":
				lvl, _ = strconv.Atoi(attr(t, "ilvl"))
			case "numFmt":
				if absID != "" && lvl >= 0 {
					f := attr(t, "val")
					abstract[absID][lvl] = f != "bullet" && f != "none"
				}
			case "num":
				numID = attr(t, "numId")
			case "abstractNumId":
				if numID != "" {
					numToAbs[numID] = attr(t, "val")
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "abstractNum":
				absID = ""
			case "lvl":
				lvl = -1
			case "num":
				numID = ""
			}
		}
	}
	out := map[string]map[int]bool{}
	for n, a := range numToAbs {
		out[n] = abstract[a]
	}
	return out, nil
}

// ---------- conversion ----------

type converter struct {
	styles    map[string]style
	numbering map[string]map[int]bool
	resolve   Resolver
	rep       MarkdownReport
	kept      map[string]bool
}

// lookup follows a style's basedOn chain until want reports a value.
func (c *converter) lookup(id string, want func(style) bool) (style, bool) {
	for i := 0; i < 12 && id != ""; i++ {
		s, ok := c.styles[id]
		if !ok {
			return style{}, false
		}
		if want(s) {
			return s, true
		}
		id = s.basedOn
	}
	return style{}, false
}

var headingName = regexp.MustCompile(`^heading ([1-6])$`)

// kind is what a paragraph becomes: heading level, list item or quote.
func (c *converter) kind(p para) (heading int, list, numbered, quote bool) {
	if s, ok := c.lookup(p.style, func(s style) bool { return headingName.MatchString(s.name) || s.name == "title" }); ok {
		if s.name == "title" {
			return 1, false, false, false
		}
		n, _ := strconv.Atoi(headingName.FindStringSubmatch(s.name)[1])
		return n, false, false, false
	}
	outline := p.outline
	if outline < 0 {
		if s, ok := c.lookup(p.style, func(s style) bool { return s.outline >= 0 }); ok {
			outline = s.outline
		}
	}
	if outline >= 0 && outline <= 5 {
		return outline + 1, false, false, false
	}
	name := ""
	if s, ok := c.styles[p.style]; ok {
		name = s.name
	}
	if p.list {
		return 0, true, c.numbering[p.numID][p.ilvl], false
	}
	switch {
	case strings.HasPrefix(name, "list bullet"):
		return 0, true, false, false
	case strings.HasPrefix(name, "list number"):
		return 0, true, true, false
	case name == "quote" || name == "intense quote" || name == "block text":
		return 0, false, false, true
	}
	return 0, false, false, false
}

var referencesHeading = regexp.MustCompile(`(?i)^(references?|bibliography|works cited|literature cited|reference list)$`)

var listLevel = regexp.MustCompile(`^list (?:bullet|number) ([2-9])$`)

func (c *converter) document(paras []para) string {
	var b strings.Builder
	prevList := false
	lastHeading := -1 // byte offset where the last block began, if it was a heading
	lastHeadingText := ""
	for _, p := range paras {
		heading, list, numbered, quote := c.kind(p)
		if heading > 0 {
			text := strings.TrimSpace(c.inline(p.segs, true))
			if text == "" {
				continue
			}
			if s, ok := c.styles[p.style]; ok && s.name == "title" && c.rep.Title == "" {
				c.rep.Title = plain(p.segs)
			}
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			lastHeading, lastHeadingText = b.Len(), plain(p.segs)
			b.WriteString(strings.Repeat("#", heading) + " " + text)
			prevList = false
			continue
		}
		text := strings.TrimSpace(c.inline(p.segs, false))
		if text == "" {
			continue
		}
		switch {
		case list:
			if s, ok := c.styles[p.style]; ok && !p.list {
				if m := listLevel.FindStringSubmatch(s.name); m != nil {
					p.ilvl = int(m[1][0]-'0') - 1
				}
			}
			if b.Len() > 0 {
				if prevList {
					b.WriteString("\n")
				} else {
					b.WriteString("\n\n")
				}
			}
			marker := "- "
			indent := strings.Repeat("  ", p.ilvl)
			if numbered {
				marker, indent = "1. ", strings.Repeat("   ", p.ilvl)
			}
			b.WriteString(indent + marker + text)
		case quote:
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString("> " + text)
		default:
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(escapeLineStart(text))
		}
		prevList = list
		lastHeading = -1
	}
	out := b.String()
	// A "References" heading with nothing under it held the reference list,
	// which Write builds for itself.
	if lastHeading >= 0 && referencesHeading.MatchString(strings.TrimSpace(lastHeadingText)) {
		out = strings.TrimRight(out[:lastHeading], "\n")
	}
	if out != "" {
		out += "\n"
	}
	return out
}

func plain(segs []segment) string {
	var b strings.Builder
	for _, s := range segs {
		if s.cite != nil {
			b.WriteString(s.cite.Text)
		} else {
			b.WriteString(s.text)
		}
	}
	return strings.TrimSpace(spaceRe.ReplaceAllString(b.String(), " "))
}

// inline renders a paragraph's runs. Headings carry no bold or italics of
// their own: the heading style already sets them.
func (c *converter) inline(segs []segment, heading bool) string {
	var b strings.Builder
	for i := 0; i < len(segs); i++ {
		s := segs[i]
		if s.cite != nil {
			b.WriteString(c.citation(*s.cite))
			continue
		}
		// Join neighbouring runs that look the same.
		bold, italic := c.format(s.fmt)
		text := s.text
		for i+1 < len(segs) && segs[i+1].cite == nil {
			nb, ni := c.format(segs[i+1].fmt)
			if nb != bold || ni != italic {
				break
			}
			i++
			text += segs[i].text
		}
		text = c.typedCitations(text)
		if heading {
			bold, italic = false, false
		}
		b.WriteString(emphasis(text, bold, italic))
	}
	return spaceRe.ReplaceAllString(b.String(), " ")
}

// format is a run's bold and italic, from its own formatting or else its
// character style.
func (c *converter) format(f runFormat) (bold, italic bool) {
	bold, italic = f.bold, f.italic
	if !f.boldSet {
		if s, ok := c.lookup(f.style, func(s style) bool { return s.boldSet }); ok {
			bold = s.bold
		}
	}
	if !f.italicSet {
		if s, ok := c.lookup(f.style, func(s style) bool { return s.italSet }); ok {
			italic = s.italic
		}
	}
	return
}

// citation renders a field or content-control citation.
func (c *converter) citation(ct Citation) string {
	c.rep.Citations++
	if keys, ok := c.keys(ct.Items); ok {
		c.rep.Linked++
		return "[" + keys + "]"
	}
	c.keep(ct.Text)
	return escapeText(ct.Text)
}

func (c *converter) keys(items []Item) (string, bool) {
	if len(items) == 0 || c.resolve == nil {
		return "", false
	}
	var keys []string
	seen := map[string]bool{}
	for _, it := range items {
		k, ok := c.resolve(it)
		if !ok {
			return "", false
		}
		if !seen[k] {
			seen[k] = true
			keys = append(keys, "@"+k)
		}
	}
	return strings.Join(keys, "; "), true
}

func (c *converter) keep(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		text = "(citation with no text)"
	}
	if !c.kept[text] {
		c.kept[text] = true
		c.rep.Kept = append(c.rep.Kept, text)
	}
}

const citeMark = '' // stands in for "[" of a converted citation until escaping is done

// typedCitations turns typed author–year citations, "(Smith et al., 2020;
// Doe, 2019)", into [@Smith2020; @Doe2019] when every work is in the library.
// Narrative ones, "Smith et al. (2020)", and ones with a prefix such as
// "(see Smith, 2020)" are left as they are.
func (c *converter) typedCitations(text string) string {
	var b strings.Builder
	last := 0
	for _, m := range authorYearParen.FindAllStringSubmatchIndex(text, -1) {
		inner := text[m[2]:m[3]]
		var items []Item
		ok := true
		for _, part := range strings.Split(inner, ";") {
			part = strings.TrimSpace(part)
			sm := surnameRe.FindStringIndex(part)
			if sm == nil || sm[0] != 0 || notSurnames[strings.TrimSuffix(part[:sm[1]], ".")] {
				ok = false
				break
			}
			its := textItems(part, "")
			if len(its) == 0 {
				ok = false
				break
			}
			items = append(items, its...)
		}
		if !ok {
			continue // prose in brackets, a narrative citation or one with a prefix
		}
		c.rep.Citations++
		keys, found := c.keys(items)
		if !found {
			c.keep(text[m[0]:m[1]])
			continue
		}
		c.rep.Linked++
		b.WriteString(text[last:m[0]])
		b.WriteRune(citeMark)
		b.WriteString(keys + "]")
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

// ---------- Markdown escaping ----------

var (
	underscoreEdge = regexp.MustCompile(`(^|[^\p{L}\p{N}])_|_([^\p{L}\p{N}]|$)`)
	lineStart      = regexp.MustCompile(`^(#|>|[-+] |\d+[.)] )`)
)

// escapeText escapes what would otherwise turn into Markdown or a citation.
// Citations converted above are marked with citeMark and come back intact.
func escapeText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "*", `\*`)
	s = strings.ReplaceAll(s, "`", "\\`")
	s = strings.ReplaceAll(s, "[@", `\[@`)
	s = underscoreEdge.ReplaceAllStringFunc(s, func(m string) string { return strings.Replace(m, "_", `\_`, 1) })
	return strings.ReplaceAll(s, string(citeMark), "[")
}

func escapeLineStart(s string) string {
	if m := lineStart.FindString(s); m != "" {
		if m[0] >= '0' && m[0] <= '9' {
			i := strings.IndexAny(s, ".)")
			return s[:i] + `\` + s[i:]
		}
		return `\` + s
	}
	return s
}

// emphasis escapes text and wraps it in ** and *, keeping spaces outside the
// markers so the Markdown stays valid.
func emphasis(text string, bold, italic bool) string {
	text = escapeText(text)
	if !bold && !italic {
		return text
	}
	core := strings.TrimSpace(text)
	if core == "" {
		return text
	}
	lead := text[:strings.Index(text, core)]
	trail := text[len(lead)+len(core):]
	mark := "*"
	if bold && italic {
		mark = "***"
	} else if bold {
		mark = "**"
	}
	return lead + mark + core + mark + trail
}
