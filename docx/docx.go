// Package docx pulls cited sentences out of a Word document.
//
// It understands three kinds of citation:
//   - Mendeley Desktop / Zotero field codes (ADDIN CSL_CITATION {json})
//   - Mendeley Cite content controls (tag MENDELEY_CITATION_v3_<base64 json>)
//   - plain typed author-year text such as (Smith et al., 2020; Doe, 2019)
//
// Numeric citations typed as plain text ([12]) are recognised but carry no
// paper information, so they are reported rather than matched.
package docx

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Item is one cited work, as much as the document tells us about it.
type Item struct {
	DOI    string
	Title  string
	Family string // first author's family name
	Year   string
}

// Citation is one in-text citation, possibly citing several works.
type Citation struct {
	Text   string // as it appears in the document, e.g. "(Smith et al., 2020)"
	Items  []Item
	Source string // "field", "content-control", "text" or "numeric"
}

// Sentence is a sentence that carries at least one citation.
type Sentence struct {
	Paragraph int    // 1-based paragraph number in the body
	Original  string // the sentence with its citations
	Claim     string // the sentence with citations removed
	Citations []Citation
}

// ExtractFile opens a .docx and returns its cited sentences.
func ExtractFile(path string) ([]Sentence, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("%s is not a .docx (zip) file: %w", path, err)
	}
	defer zr.Close()
	return extractZip(&zr.Reader)
}

// Extract reads a .docx from r.
func Extract(r io.ReaderAt, size int64) ([]Sentence, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("not a .docx (zip) file: %w", err)
	}
	return extractZip(zr)
}

func extractZip(zr *zip.Reader) ([]Sentence, error) {
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		paras, err := paragraphs(rc)
		if err != nil {
			return nil, err
		}
		var out []Sentence
		for i, p := range paras {
			out = append(out, sentences(i+1, p.segs)...)
		}
		return out, nil
	}
	return nil, fmt.Errorf("word/document.xml not found")
}

// ---------- XML walk ----------

type segment struct {
	text string
	cite *Citation // non-nil: this segment is a citation
	fmt  runFormat
}

// runFormat is the direct formatting of a run, plus its character style.
type runFormat struct {
	bold, italic, boldSet, italicSet bool
	style                            string // character style id (w:rStyle)
}

// para is one paragraph: its text and citations, and what Markdown needs
// to know about its kind.
type para struct {
	segs    []segment
	style   string // paragraph style id (w:pStyle)
	outline int    // w:outlineLvl set on the paragraph, else -1
	list    bool   // has w:numPr
	numID   string
	ilvl    int
}

type field struct {
	instr    strings.Builder
	inResult bool
	result   strings.Builder
}

type sdt struct {
	tag     string
	content bool
	text    strings.Builder
}

func paragraphs(r io.Reader) ([]para, error) {
	dec := xml.NewDecoder(r)
	var (
		paras   []para
		cur     []segment
		props   = para{outline: -1}
		inPara  int
		inPPr   int
		inRun   int
		run     runFormat
		fields  []*field
		sdts    []*sdt
		inInstr bool
		inText  bool
		inDel   int
	)
	citeSDT := func() *sdt {
		for i := len(sdts) - 1; i >= 0; i-- {
			if sdts[i].content && strings.HasPrefix(sdts[i].tag, "MENDELEY_CITATION") {
				return sdts[i]
			}
		}
		return nil
	}
	write := func(s string) {
		if inDel > 0 {
			return
		}
		// A bibliography or table of contents is generated text, not prose.
		for _, f := range fields {
			if isDropInstr(f.instr.String()) {
				return
			}
		}
		for _, sd := range sdts {
			if sd.content && isDropTag(sd.tag) {
				return
			}
		}
		if len(fields) > 0 {
			top := fields[len(fields)-1]
			// Text inside a citation field belongs to that citation.
			for i := len(fields) - 1; i >= 0; i-- {
				if isCiteInstr(fields[i].instr.String()) {
					if top.inResult {
						fields[i].result.WriteString(s)
					}
					return
				}
			}
			if !top.inResult {
				return
			}
		}
		if sd := citeSDT(); sd != nil {
			sd.text.WriteString(s)
			return
		}
		if n := len(cur); n > 0 && cur[n-1].cite == nil && cur[n-1].fmt == run {
			cur[n-1].text += s
			return
		}
		cur = append(cur, segment{text: s, fmt: run})
	}
	// <w:b/> and <w:b w:val="true"/> turn formatting on; w:val="0" or "false" off.
	on := func(e xml.StartElement) bool {
		v := attr(e, "val")
		return v != "0" && v != "false" && v != "off" && v != "none"
	}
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
			case "p":
				if inPara == 0 {
					cur = nil
					props = para{outline: -1}
				}
				inPara++
			case "pPr":
				inPPr++
			case "pStyle":
				if inPPr > 0 && inPara == 1 {
					props.style = attr(t, "val")
				}
			case "outlineLvl":
				if inPPr > 0 && inPara == 1 {
					if n, err := strconv.Atoi(attr(t, "val")); err == nil {
						props.outline = n
					}
				}
			case "numId":
				if inPPr > 0 && inPara == 1 {
					props.numID = attr(t, "val")
					props.list = props.numID != "0"
				}
			case "ilvl":
				if inPPr > 0 && inPara == 1 {
					props.ilvl, _ = strconv.Atoi(attr(t, "val"))
				}
			case "r":
				inRun++
				run = runFormat{}
			case "b":
				if inRun > 0 && inPPr == 0 {
					run.bold, run.boldSet = on(t), true
				}
			case "i":
				if inRun > 0 && inPPr == 0 {
					run.italic, run.italicSet = on(t), true
				}
			case "rStyle":
				if inRun > 0 && inPPr == 0 {
					run.style = attr(t, "val")
				}
			case "t":
				inText = true
			case "instrText":
				inInstr = true
			case "del":
				inDel++
			case "tab", "br", "cr":
				write(" ")
			case "fldChar":
				switch attr(t, "fldCharType") {
				case "begin":
					fields = append(fields, &field{})
				case "separate":
					if len(fields) > 0 {
						fields[len(fields)-1].inResult = true
					}
				case "end":
					if len(fields) > 0 {
						f := fields[len(fields)-1]
						fields = fields[:len(fields)-1]
						closeField(f, &cur, write)
					}
				}
			case "fldSimple":
				f := &field{inResult: true}
				f.instr.WriteString(attr(t, "instr"))
				fields = append(fields, f)
			case "sdt":
				sdts = append(sdts, &sdt{})
			case "tag":
				if len(sdts) > 0 {
					sdts[len(sdts)-1].tag = attr(t, "val")
				}
			case "sdtContent":
				if len(sdts) > 0 {
					sdts[len(sdts)-1].content = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				inPara--
				if inPara == 0 {
					props.segs = cur
					paras = append(paras, props)
					cur = nil
				}
			case "pPr":
				inPPr--
			case "r":
				inRun--
				run = runFormat{}
			case "t":
				inText = false
			case "instrText":
				inInstr = false
			case "del":
				inDel--
			case "fldSimple":
				if len(fields) > 0 {
					f := fields[len(fields)-1]
					fields = fields[:len(fields)-1]
					closeField(f, &cur, write)
				}
			case "sdt":
				if len(sdts) > 0 {
					sd := sdts[len(sdts)-1]
					sdts = sdts[:len(sdts)-1]
					if strings.HasPrefix(sd.tag, "MENDELEY_CITATION") {
						c := Citation{Text: strings.TrimSpace(sd.text.String()), Source: "content-control"}
						c.Items = mendeleyTag(sd.tag)
						cur = append(cur, segment{cite: &c})
					}
				}
			}
		case xml.CharData:
			switch {
			case inInstr && len(fields) > 0:
				fields[len(fields)-1].instr.Write(t)
			case inText:
				write(string(t))
			}
		}
	}
	return paras, nil
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// isDropInstr reports fields whose text is generated from elsewhere: a
// reference list (Mendeley, Zotero, EndNote) or a table of contents.
func isDropInstr(instr string) bool {
	s := strings.TrimSpace(instr)
	return strings.Contains(s, "BIBLIOGRAPHY") || strings.HasPrefix(s, "ADDIN ZOTERO_BIBL") ||
		strings.HasPrefix(s, "ADDIN EN.REFLIST") || strings.HasPrefix(s, "TOC ") || s == "TOC"
}

func isDropTag(tag string) bool { return strings.HasPrefix(tag, "MENDELEY_BIBLIOGRAPHY") }

func isCiteInstr(instr string) bool {
	s := strings.TrimSpace(instr)
	return strings.HasPrefix(s, "ADDIN CSL_CITATION") ||
		strings.HasPrefix(s, "ADDIN ZOTERO_ITEM") ||
		strings.HasPrefix(s, "ADDIN Mendeley Citation")
}

// closeField emits a citation segment for a citation field. Other fields
// (page numbers, cross references) already had their result text written.
func closeField(f *field, cur *[]segment, write func(string)) {
	instr := f.instr.String()
	if !isCiteInstr(instr) {
		return
	}
	c := Citation{Text: strings.TrimSpace(f.result.String()), Source: "field"}
	if i := strings.Index(instr, "{"); i >= 0 {
		c.Items = cslItems(instr[i:])
	}
	*cur = append(*cur, segment{cite: &c})
}

// ---------- CSL JSON ----------

type cslCitation struct {
	CitationItems []struct {
		ItemData struct {
			DOI    string `json:"DOI"`
			Title  string `json:"title"`
			Author []struct {
				Family  string `json:"family"`
				Literal string `json:"literal"`
			} `json:"author"`
			Issued struct {
				DateParts [][]any `json:"date-parts"`
			} `json:"issued"`
		} `json:"itemData"`
	} `json:"citationItems"`
}

func cslItems(js string) []Item {
	var c cslCitation
	if err := json.NewDecoder(strings.NewReader(js)).Decode(&c); err != nil {
		return nil
	}
	var out []Item
	for _, ci := range c.CitationItems {
		d := ci.ItemData
		it := Item{DOI: d.DOI, Title: d.Title}
		if len(d.Author) > 0 {
			it.Family = d.Author[0].Family
			if it.Family == "" {
				it.Family = d.Author[0].Literal
			}
		}
		if len(d.Issued.DateParts) > 0 && len(d.Issued.DateParts[0]) > 0 {
			it.Year = fmt.Sprint(d.Issued.DateParts[0][0])
		}
		out = append(out, it)
	}
	return out
}

func mendeleyTag(tag string) []Item {
	enc := strings.TrimPrefix(tag, "MENDELEY_CITATION_v3_")
	if enc == tag {
		return nil
	}
	for _, e := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := e.DecodeString(enc); err == nil {
			return cslItems(string(b))
		}
	}
	return nil
}

// ---------- sentences ----------

const placeholderBase = ''

var (
	authorYearParen = regexp.MustCompile(`\(([^()]*\b(?:1[89]|20)\d{2}[a-z]?\b[^()]*)\)`)
	numericBracket  = regexp.MustCompile(`\[\s*\d+(?:\s*[-–,]\s*\d+)*\s*\]`)
	yearRe          = regexp.MustCompile(`\b((?:1[89]|20)\d{2})[a-z]?\b`)
	surnameRe       = regexp.MustCompile(`\p{Lu}[\p{L}'’\-]+`)
	trailingAuthor  = regexp.MustCompile(`(\p{Lu}[\p{L}'’\-]+)(?:\s+et\s+al\.?|\s+(?:and|&)\s+\p{Lu}[\p{L}'’\-]+)?\s*$`)
	onlyYears       = regexp.MustCompile(`^[\s,]*(?:(?:1[89]|20)\d{2}[a-z]?[\s,]*)+$`)
	spaceRe         = regexp.MustCompile(`\s+`)
	spaceBeforeP    = regexp.MustCompile(`\s+([.,;:!?])`)
	emptyParens     = regexp.MustCompile(`\(\s*\)|\[\s*\]`)
)

var notSurnames = map[string]bool{"See": true, "In": true, "For": true, "Cf": true, "Reviewed": true, "Table": true, "Figure": true, "Fig": true}

func sentences(paraNo int, segs []segment) []Sentence {
	var b strings.Builder
	var cites []Citation
	for _, s := range segs {
		if s.cite != nil {
			b.WriteRune(placeholderBase + rune(len(cites)))
			cites = append(cites, *s.cite)
			continue
		}
		b.WriteString(s.text)
	}
	var out []Sentence
	for _, raw := range splitSentences(b.String()) {
		if s, ok := buildSentence(paraNo, raw, cites); ok {
			out = append(out, s)
		}
	}
	return out
}

func isPlaceholder(r rune) bool { return r >= placeholderBase && r < placeholderBase+6000 }

var abbreviations = map[string]bool{
	"al": true, "e.g": true, "i.e": true, "eg": true, "ie": true, "fig": true, "figs": true, "eq": true,
	"vs": true, "cf": true, "approx": true, "ca": true, "dr": true, "prof": true, "no": true, "vol": true,
	"pp": true, "p": true, "ref": true, "refs": true, "resp": true, "sp": true, "spp": true, "etc": true,
	"mr": true, "mrs": true, "ms": true, "st": true, "ch": true, "sec": true, "suppl": true,
}

// splitSentences splits on . ! ? followed by space and a non-lowercase
// letter, keeping a citation that sits just after the full stop with the
// sentence before it.
func splitSentences(s string) []string {
	rs := []rune(s)
	var out []string
	start := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		if r == '.' && isAbbrev(rs[start:i]) {
			continue
		}
		if r == '.' && i+1 < len(rs) && unicode.IsDigit(rs[i+1]) {
			continue // 3.5
		}
		j := i + 1
		for j < len(rs) && (isPlaceholder(rs[j]) || strings.ContainsRune(`"'”’)]`, rs[j])) {
			j++
		}
		k := j
		for k < len(rs) && unicode.IsSpace(rs[k]) {
			k++
		}
		if k < len(rs) && (k == j || unicode.IsLower(rs[k])) {
			continue
		}
		out = append(out, string(rs[start:j]))
		start = k
		i = k - 1
	}
	if start < len(rs) {
		out = append(out, string(rs[start:]))
	}
	return out
}

func isAbbrev(before []rune) bool {
	k := len(before)
	j := k
	for j > 0 && (unicode.IsLetter(before[j-1]) || before[j-1] == '.') {
		j--
	}
	w := strings.ToLower(string(before[j:k]))
	if abbreviations[w] {
		return true
	}
	// single capital initial: "J. Smith"
	return k-j == 1 && unicode.IsUpper(before[j])
}

func buildSentence(paraNo int, raw string, cites []Citation) (Sentence, bool) {
	var used []Citation
	var orig strings.Builder
	for _, r := range raw {
		if isPlaceholder(r) {
			c := cites[r-placeholderBase]
			used = append(used, c)
			orig.WriteString(c.Text)
			continue
		}
		orig.WriteRune(r)
	}
	claim := strings.Map(func(r rune) rune {
		if isPlaceholder(r) {
			return ' '
		}
		return r
	}, raw)

	// plain-text author-year citations
	var kept strings.Builder
	last := 0
	for _, m := range authorYearParen.FindAllStringSubmatchIndex(claim, -1) {
		items := textItems(claim[m[2]:m[3]], claim[:m[0]])
		if len(items) == 0 {
			continue // "(between 1990 and 2000)" is prose, not a citation
		}
		used = append(used, Citation{Text: claim[m[0]:m[1]], Source: "text", Items: items})
		kept.WriteString(claim[last:m[0]])
		kept.WriteString(" ")
		last = m[1]
	}
	kept.WriteString(claim[last:])
	claim = kept.String()
	for _, m := range numericBracket.FindAllString(claim, -1) {
		used = append(used, Citation{Text: m, Source: "numeric"})
	}
	claim = numericBracket.ReplaceAllString(claim, " ")

	if len(used) == 0 {
		return Sentence{}, false
	}
	return Sentence{
		Paragraph: paraNo,
		Original:  tidy(orig.String()),
		Claim:     tidy(claim),
		Citations: used,
	}, true
}

// textItems reads "Smith et al., 2020; Doe and Roe, 2019a, 2021". If a part
// has a year but no name (narrative "Smith et al. (2020)"), the name is
// taken from the text just before the parenthesis.
func textItems(inner, before string) []Item {
	var out []Item
	for _, part := range strings.Split(inner, ";") {
		years := yearRe.FindAllStringSubmatch(part, -1)
		if len(years) == 0 {
			continue
		}
		family := ""
		for _, w := range surnameRe.FindAllString(part, -1) {
			if !notSurnames[strings.TrimSuffix(w, ".")] {
				family = w
				break
			}
		}
		if family == "" && before != "" && onlyYears.MatchString(part) {
			if m := trailingAuthor.FindStringSubmatch(before); m != nil {
				family = m[1]
			}
		}
		if family == "" {
			continue
		}
		for _, y := range years {
			out = append(out, Item{Family: family, Year: y[1]})
		}
	}
	return out
}

func tidy(s string) string {
	s = emptyParens.ReplaceAllString(s, " ")
	s = spaceRe.ReplaceAllString(s, " ")
	s = spaceBeforeP.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}
