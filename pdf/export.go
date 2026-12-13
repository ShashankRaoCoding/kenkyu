// Package pdf writes drafts as PDF files using only the fonts built into
// every PDF reader.
package pdf

import (
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/ShashankRaoCoding/kenkyu/docx"
)

type Reference struct {
	Key     string
	Authors string
	Year    string
	Title   string
	Venue   string
	DOI     string
}

// US Letter with one-inch margins, as in the Word export.
const (
	pageWidth   = 612.0
	pageHeight  = 792.0
	margin      = 72.0
	textWidth   = pageWidth - 2*margin
	bodySize    = 11.0
	leadingRate = 1.35
)

var citeKeyRE = regexp.MustCompile(`(?m)(?:^|[^\w])-?@([\w:.#$%&\-+?<>~/]+)`)
var headingRE = regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
var listRE = regexp.MustCompile(`^(\s*)([-+*]|\d+[.)])\s+(.+)$`)
var horizontalRuleRE = regexp.MustCompile(`^\s*(?:(?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$`)
var imageRE = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
var linkRE = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
var tableDividerRE = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)

// WritePDF writes a read-only PDF containing the document and cited
// APA-style references.
func WritePDF(w io.Writer, title, markdown string, refs ...Reference) error {
	d := newDocument()
	d.build(title, markdown, refs)
	return d.write(w)
}

// ---------- Markdown to layout ----------

func (d *document) build(title, markdown string, refs []Reference) {
	mapRefs := make(map[string]Reference, len(refs))
	docxRefs := make([]docx.Reference, 0, len(refs))
	for _, r := range refs {
		mapRefs[r.Key] = r
		docxRefs = append(docxRefs, docx.Reference(r))
	}
	cited := citeKeys(markdown)
	markdown = docx.RenderCitations(strings.ReplaceAll(markdown, "\r\n", "\n"), docxRefs)

	d.paragraph(parseInline(title, bold), block{size: 20, after: 8, keep: true})

	lines := strings.Split(markdown, "\n")
	titleSkipped := false
	for i := 0; i < len(lines); i++ {
		raw := strings.TrimRight(lines[i], " \t")
		trimmed := strings.TrimSpace(raw)
		switch {
		case trimmed == "":
		case strings.HasPrefix(trimmed, "```"):
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code := strings.ReplaceAll(lines[i], "\t", "    ")
				d.paragraph([]span{{text: code, style: mono}}, block{size: 9.5, indent: 18, verbatim: true})
			}
			d.space(8)
		case isTableStart(lines, i):
			i = d.table(lines, i) - 1
		case horizontalRuleRE.MatchString(raw):
			d.rule()
		case headingRE.MatchString(raw):
			m := headingRE.FindStringSubmatch(raw)
			if !titleSkipped && strings.TrimSpace(m[2]) == strings.TrimSpace(title) {
				titleSkipped = true
				continue
			}
			size := max(15-float64(len(m[1])-1)*1.5, bodySize)
			d.paragraph(parseInline(m[2], bold), block{size: size, before: 8, after: 6, keep: true})
		case listRE.MatchString(raw):
			m := listRE.FindStringSubmatch(raw)
			marker := m[2]
			if len(marker) == 1 && strings.Contains("-+*", marker) {
				marker = "•"
			}
			depth := float64(len(strings.ReplaceAll(m[1], "\t", "  ")) / 2)
			after := 2.0
			if i+1 >= len(lines) || !listRE.MatchString(lines[i+1]) {
				after = 8
			}
			d.paragraph(parseInline(m[3], regular), block{size: bodySize, indent: 36 + depth*18, marker: marker, after: after})
		case strings.HasPrefix(trimmed, ">"):
			text := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			d.paragraph(parseInline(text, regular), block{size: bodySize, indent: 36, right: 36, after: 6})
		case imageRE.MatchString(trimmed) && imageRE.ReplaceAllString(trimmed, "") == "":
			alt := imageRE.FindStringSubmatch(trimmed)[1]
			d.paragraph([]span{{text: "[Image not included: " + alt + "]", style: italic}}, block{size: bodySize, after: 8})
		default:
			d.paragraph(parseInline(raw, regular), block{size: bodySize, after: 8})
		}
	}

	d.references(cited, mapRefs)
}

func (d *document) references(cited []string, refs map[string]Reference) {
	var ordered []Reference
	for _, key := range cited {
		if r, ok := refs[key]; ok {
			ordered = append(ordered, r)
		}
	}
	if len(ordered) == 0 {
		return
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := strings.ToLower(family(ordered[i].Authors)), strings.ToLower(family(ordered[j].Authors))
		if a != b {
			return a < b
		}
		return ordered[i].Year < ordered[j].Year
	})
	d.paragraph([]span{{text: "References", style: bold}}, block{size: 15, before: 8, after: 8, keep: true})
	for _, r := range ordered {
		text := docx.FormatAPAReference(docx.Reference(r))
		spans := []span{{text: text, style: regular}}
		// APA sets the journal name in italics.
		if venue := " " + r.Venue + "."; r.Venue != "" {
			if at := strings.LastIndex(text, venue); at >= 0 {
				end := at + len(venue) - 1
				spans = []span{
					{text: text[:at+1], style: regular},
					{text: r.Venue, style: italic},
					{text: text[end:], style: regular},
				}
			}
		}
		d.paragraph(spans, block{size: bodySize, hanging: 36, after: 6})
	}
}

// parseInline splits one line of Markdown into styled spans. Underscores
// inside words, as in gene_names, are left alone.
func parseInline(s string, base style) []span {
	s = imageRE.ReplaceAllString(s, "[Image not included: $1]")
	s = linkRE.ReplaceAllString(s, "$1")
	r := []rune(s)
	var out []span
	var text strings.Builder
	cur := base
	flush := func() {
		if text.Len() > 0 {
			out = append(out, span{text: text.String(), style: cur})
			text.Reset()
		}
	}
	// open holds the markers waiting for their closing pair.
	open := map[string]bool{}
	for i := 0; i < len(r); i++ {
		c := r[i]
		if c == '\\' && i+1 < len(r) && strings.ContainsRune("\\`*_[]()#+-.!@>|~", r[i+1]) {
			i++
			text.WriteRune(r[i])
			continue
		}
		if c == '`' {
			if end := indexRune(r, i+1, '`'); end > 0 {
				flush()
				out = append(out, span{text: string(r[i+1 : end]), style: mono})
				i = end
				continue
			}
		}
		if c != '*' && c != '_' {
			text.WriteRune(c)
			continue
		}
		n := 1
		if i+1 < len(r) && r[i+1] == c {
			n = 2
		}
		marker := string(r[i : i+n])
		before := i > 0 && !isSpace(r[i-1])
		after := i+n < len(r) && !isSpace(r[i+n])
		inWord := c == '_' && i > 0 && isWord(r[i-1]) && i+n < len(r) && isWord(r[i+n])
		toggle := false
		if !inWord {
			if open[marker] && before {
				toggle, open[marker] = true, false
			} else if !open[marker] && after && strings.Contains(string(r[i+n:]), marker) {
				toggle, open[marker] = true, true
			}
		}
		if toggle {
			flush()
			if n == 2 {
				cur ^= bold
			} else {
				cur ^= italic
			}
		} else {
			text.WriteString(marker)
		}
		i += n - 1
	}
	flush()
	return out
}

func indexRune(r []rune, from int, c rune) int {
	for i := from; i < len(r); i++ {
		if r[i] == c {
			return i
		}
	}
	return -1
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' }

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func citeKeys(markdown string) []string {
	seen := make(map[string]bool)
	var keys []string
	for _, m := range citeKeyRE.FindAllStringSubmatch(markdown, -1) {
		key := m[1]
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys
}

func family(authors string) string {
	first := strings.TrimSpace(strings.Split(authors, ";")[0])
	if first == "" {
		return "Unknown"
	}
	if family, _, ok := strings.Cut(first, ","); ok {
		return strings.TrimSpace(family)
	}
	parts := strings.Fields(first)
	return parts[len(parts)-1]
}
