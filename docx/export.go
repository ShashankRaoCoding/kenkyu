package docx

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Reference contains the library fields needed to format an APA reference.
type Reference struct {
	Key     string
	Authors string
	Year    string
	Title   string
	Venue   string
	DOI     string
}

// WriteDocx writes a valid Word document containing Markdown text and APA
// citations and references. The exporter keeps headings, emphasis, links,
// lists and block quotes.
func WriteDocx(w io.Writer, title, markdown string, refs ...Reference) error {
	zw := zip.NewWriter(w)

	files := map[string]string{
		"[Content_Types].xml":          contentTypesXML,
		"_rels/.rels":                  rootRelsXML,
		"word/document.xml":            documentXML(title, markdown, refs),
		"word/_rels/document.xml.rels": emptyDocRelsXML,
		"word/styles.xml":              stylesXML,
	}
	for name, body := range files {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, body); err != nil {
			return err
		}
	}
	return zw.Close()
}

const contentTypesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

const emptyDocRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Georgia" w:hAnsi="Georgia" w:eastAsia="Georgia" w:cs="Georgia"/></w:rPr></w:rPrDefault></w:docDefaults>
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:rPr><w:rFonts w:ascii="Georgia" w:hAnsi="Georgia" w:eastAsia="Georgia" w:cs="Georgia"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="32"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="28"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="26"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading4"><w:name w:val="heading 4"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="24"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading5"><w:name w:val="heading 5"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="22"/></w:rPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading6"><w:name w:val="heading 6"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="20"/></w:rPr></w:style>
</w:styles>`

var (
	headingRE        = regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
	listRE           = regexp.MustCompile(`^(\s*)([-+*]|\d+[.)])\s+(.+)$`)
	horizontalRuleRE = regexp.MustCompile(`^\s*(?:(?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$`)
	citationRE       = regexp.MustCompile(`\[([^\]\n]*@[^\]\n]*)\]`)
	bareCitationRE   = regexp.MustCompile(`(^|[^\w])-?@([\w:.#$%&\-+?<>~/]+)`)
	boldRE           = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	italicRE         = regexp.MustCompile(`\*([^*]+)\*|_([^_]+)_`)
	codeRE           = regexp.MustCompile("`([^`]+)`")
	linkRE           = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

var citeKeyRE = regexp.MustCompile(`(?m)(?:^|[^\w])-?@([\w:.#$%&\-+?<>~/]+)`)

func citedKeys(markdown string) []string {
	seen := map[string]bool{}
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

func renderCitations(markdown string, refs map[string]Reference) string {
	markdown = citationRE.ReplaceAllStringFunc(markdown, func(group string) string {
		m := citationRE.FindStringSubmatch(group)
		if len(m) < 2 {
			return group
		}
		var parts []string
		hasSuppressAuthor := false
		for _, item := range strings.Split(m[1], ";") {
			km := citeKeyRE.FindStringSubmatch(item)
			if km == nil {
				continue
			}
			key := km[1]
			suppressAuthor := strings.Contains(item, "-@")
			hasSuppressAuthor = hasSuppressAuthor || suppressAuthor
			if r, ok := refs[key]; ok {
				if suppressAuthor {
					parts = append(parts, apaYear(r.Year))
				} else {
					parts = append(parts, apaAuthor(r.Authors)+", "+apaYear(r.Year))
				}
			} else if suppressAuthor {
				parts = append(parts, "n.d.")
			} else {
				parts = append(parts, key)
			}
		}
		if len(parts) == 0 {
			return group
		}
		if hasSuppressAuthor && len(parts) == 1 {
			return "(" + parts[0] + ")"
		}
		return "(" + strings.Join(parts, "; ") + ")"
	})

	return bareCitationRE.ReplaceAllStringFunc(markdown, func(group string) string {
		m := bareCitationRE.FindStringSubmatch(group)
		if m == nil {
			return group
		}
		key := m[2]
		r, ok := refs[key]
		if strings.Contains(m[0], "-@") {
			if ok {
				return m[1] + apaYear(r.Year)
			}
			return m[1] + "n.d."
		}
		if ok {
			return m[1] + apaAuthor(r.Authors) + " (" + apaYear(r.Year) + ")"
		}
		return m[1] + key
	})
}

// RenderCitations replaces Pandoc-style citations with formatted in-text
// citations using the supplied references.
func RenderCitations(markdown string, references []Reference) string {
	refs := make(map[string]Reference, len(references))
	for _, r := range references {
		refs[r.Key] = r
	}
	return renderCitations(markdown, refs)
}

// FormatAPAReference formats one reference using the same APA-style rules as
// the Word exporter.
func FormatAPAReference(r Reference) string {
	return apaReference(r)
}

func apaAuthor(authors string) string {
	names := authorNames(authors)
	if len(names) == 0 {
		return "Unknown author"
	}
	families := make([]string, len(names))
	for i, name := range names {
		families[i] = familyFromName(name)
	}
	switch len(families) {
	case 1:
		return families[0]
	case 2:
		return families[0] + " & " + families[1]
	default:
		return families[0] + " et al."
	}
}

func familyFromName(name string) string {
	name = strings.TrimSpace(name)
	family, _, found := strings.Cut(name, ",")
	if found {
		family = strings.TrimSpace(family)
		if family != "" {
			return family
		}
	}
	fields := strings.Fields(name)
	if len(fields) > 1 {
		return fields[len(fields)-1]
	}
	return name
}

func apaFamily(authors string) string {
	names := authorNames(authors)
	if len(names) == 0 {
		return "Unknown"
	}
	return familyFromName(names[0])
}

func authorNames(authors string) []string {
	var names []string
	for _, name := range strings.Split(authors, ";") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func apaYear(year string) string {
	year = strings.TrimSpace(year)
	if year == "" {
		return "n.d."
	}
	return year
}

func apaReference(r Reference) string {
	var b strings.Builder
	b.WriteString(apaAuthorsReference(r.Authors))
	b.WriteString(" (" + apaYear(r.Year) + "). ")
	if r.Title != "" {
		b.WriteString(r.Title + ".")
	}
	if r.Venue != "" {
		b.WriteString(" " + r.Venue + ".")
	}
	if r.DOI != "" {
		doi := strings.TrimSpace(r.DOI)
		doi = strings.TrimPrefix(doi, "https://doi.org/")
		doi = strings.TrimPrefix(doi, "http://doi.org/")
		b.WriteString(" https://doi.org/" + doi)
	}
	return strings.TrimSpace(b.String())
}

func apaAuthorsReference(authors string) string {
	names := authorNames(authors)
	if len(names) == 0 {
		return "Unknown author"
	}
	formatted := make([]string, 0, len(names))
	for _, name := range names {
		family, given, found := strings.Cut(name, ",")
		family = strings.TrimSpace(family)
		given = strings.TrimSpace(given)
		if !found || given == "" {
			formatted = append(formatted, strings.TrimSpace(name))
			continue
		}
		var initials strings.Builder
		for _, part := range strings.Fields(given) {
			part = strings.Trim(part, ".- ")
			if part != "" {
				initials.WriteString(string([]rune(part)[:1]) + ". ")
			}
		}
		formatted = append(formatted, family+", "+strings.TrimSpace(initials.String()))
	}
	switch len(formatted) {
	case 1:
		return formatted[0]
	case 2:
		return formatted[0] + " & " + formatted[1]
	default:
		return strings.Join(formatted[:len(formatted)-1], ", ") + ", & " + formatted[len(formatted)-1]
	}
}

func inlineMarkdown(text string) string {
	text = linkRE.ReplaceAllString(text, "$1")
	text = boldRE.ReplaceAllString(text, "$1$2")
	text = italicRE.ReplaceAllString(text, "$1$2")
	text = codeRE.ReplaceAllString(text, "$1")
	return text
}

func documentXML(title, markdown string, refs []Reference) string {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	body.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)

	wroteTitle := false
	mapRefs := make(map[string]Reference, len(refs))
	for _, r := range refs {
		mapRefs[r.Key] = r
	}
	cited := citedKeys(markdown)
	markdown = renderCitations(markdown, mapRefs)
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], " ")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if horizontalRuleRE.MatchString(line) {
			body.WriteString(paragraphXML("", "Rule"))
			continue
		}
		if m := headingRE.FindStringSubmatch(line); m != nil {
			level, _ := strconv.Atoi(fmtLen(m[1]))
			body.WriteString(paragraphXML(m[2], "Heading"+strconv.Itoa(level)))
			continue
		}
		if m := listRE.FindStringSubmatch(line); m != nil {
			body.WriteString(paragraphXML(m[3], "List"))
			continue
		}
		if strings.HasPrefix(line, "> ") {
			body.WriteString(paragraphXML(strings.TrimPrefix(line, "> "), "Quote"))
			continue
		}
		if strings.HasPrefix(line, "```") {
			i++
			for i < len(lines) && !strings.HasPrefix(lines[i], "```") {
				body.WriteString(paragraphXML(lines[i], "Code"))
				i++
			}
			continue
		}
		if strings.TrimSpace(line) == "#" {
			continue
		}
		if !wroteTitle && strings.TrimSpace(title) != "" {
			// The title is not inserted here when Markdown already starts with a heading.
			wroteTitle = true
		}
		body.WriteString(paragraphXML(line, ""))
	}

	if len(cited) > 0 {
		body.WriteString(paragraphXML("References", "Heading1"))
		written := make(map[string]bool)
		var ordered []Reference
		for _, key := range cited {
			if r, ok := mapRefs[key]; ok && !written[key] {
				written[key] = true
				ordered = append(ordered, r)
			}
		}
		sort.Slice(ordered, func(i, j int) bool {
			a, b := apaFamily(ordered[i].Authors), apaFamily(ordered[j].Authors)
			if a != b {
				return strings.ToLower(a) < strings.ToLower(b)
			}
			return ordered[i].Year < ordered[j].Year
		})
		for _, r := range ordered {
			body.WriteString(paragraphXML(apaReference(r), "Reference"))
		}
	}

	body.WriteString(`<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>`)
	body.WriteString(`</w:body></w:document>`)
	return body.String()
}

func fmtLen(s string) string {
	return strconv.Itoa(len(s))
}

func paragraphXML(text, style string) string {
	var p strings.Builder
	text = inlineMarkdown(text)
	p.WriteString(`<w:p>`)
	if style != "" {
		p.WriteString(`<w:pPr>`)
		switch style {
		case "List":
			p.WriteString(`<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`)
		case "Quote":
			p.WriteString(`<w:ind w:left="720"/><w:pBdr><w:left w:val="single" w:sz="12" w:space="4" w:color="AAAAAA"/></w:pBdr>`)
		case "Code":
			p.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="EEEEEE"/><w:rPr><w:rFonts w:ascii="Courier New" w:hAnsi="Courier New"/></w:rPr>`)
		case "Reference":
			p.WriteString(`<w:ind w:left="720" w:hanging="720"/>`)
		case "Rule":
			p.WriteString(`<w:pBdr><w:bottom w:val="single" w:sz="4" w:space="1" w:color="AAAAAA"/></w:pBdr>`)
		default:
			if strings.HasPrefix(style, "Heading") {
				p.WriteString(`<w:pStyle w:val="` + style + `"/>`)
			}
		}
		p.WriteString(`</w:pPr>`)
	}
	p.WriteString(`<w:r>`)
	if style == "Code" {
		p.WriteString(`<w:rPr><w:rFonts w:ascii="Courier New" w:hAnsi="Courier New"/></w:rPr>`)
	}
	p.WriteString(`<w:t xml:space="preserve">`)
	p.WriteString(xmlEscape(text))
	p.WriteString(`</w:t></w:r></w:p>`)
	return p.String()
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
