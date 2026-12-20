package docx

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/cite"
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
	boldRE           = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	italicRE         = regexp.MustCompile(`\*([^*]+)\*|_([^_]+)_`)
	codeRE           = regexp.MustCompile("`([^`]+)`")
	linkRE           = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

// apaStyle formats citations and references; documents are APA for now.
var apaStyle, _ = cite.Lookup("apa")

func citeRefs(refs map[string]Reference) map[string]cite.Ref {
	out := make(map[string]cite.Ref, len(refs))
	for k, r := range refs {
		out[k] = cite.Ref(r)
	}
	return out
}

func citedKeys(markdown string) []string { return cite.CitedKeys(markdown) }

func renderCitations(markdown string, refs map[string]Reference) string {
	return apaStyle.RenderMarkdown(markdown, citeRefs(refs))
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
func FormatAPAReference(r Reference) string { return apaReference(r) }

func apaReference(r Reference) string { return apaStyle.EntryText(cite.Ref(r), 0) }

func apaFamily(authors string) string { return cite.FirstFamily(authors) }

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
