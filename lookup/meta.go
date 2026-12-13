package lookup

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"
)

// Meta is what a lookup found. Authors use kenkyu's stored form,
// "Family, Given; Family, Given", the same as a BibTeX import.
type Meta struct {
	DOI     string
	Title   string
	Authors []Author
	Year    string
	Venue   string
	Source  string // where the metadata came from, for display
}

type Author struct{ Family, Given string }

// AuthorString renders "Smith, John; Doe, J." for storage.
func (m Meta) AuthorString() string {
	names := make([]string, 0, len(m.Authors))
	for _, a := range m.Authors {
		if a.Given == "" {
			names = append(names, a.Family)
		} else {
			names = append(names, a.Family+", "+a.Given)
		}
	}
	return strings.Join(names, "; ")
}

// ---------- CSL-JSON (doi.org content negotiation: Crossref, DataCite, mEDRA) ----------

type cslName struct {
	Family  string `json:"family"`
	Given   string `json:"given"`
	Literal string `json:"literal"`
	Name    string `json:"name"`
}

type cslDate struct {
	DateParts [][]any `json:"date-parts"`
	Raw       string  `json:"raw"`
	Literal   string  `json:"literal"`
}

func (d *cslDate) year() string {
	if d == nil {
		return ""
	}
	if len(d.DateParts) > 0 && len(d.DateParts[0]) > 0 {
		switch v := d.DateParts[0][0].(type) {
		case float64:
			return fmt.Sprintf("%d", int(v))
		case string:
			return yearIn(v)
		}
	}
	return yearIn(d.Raw + " " + d.Literal)
}

// stringish is a CSL field that is usually a string but sometimes a list.
type stringish string

func (s *stringish) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*s = stringish(one)
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err == nil && len(many) > 0 {
		*s = stringish(many[0])
	}
	return nil
}

type cslItem struct {
	DOI             string    `json:"DOI"`
	Title           stringish `json:"title"`
	Author          []cslName `json:"author"`
	Editor          []cslName `json:"editor"`
	Issued          *cslDate  `json:"issued"`
	PublishedPrint  *cslDate  `json:"published-print"`
	PublishedOnline *cslDate  `json:"published-online"`
	Created         *cslDate  `json:"created"`
	ContainerTitle  stringish `json:"container-title"`
	Publisher       string    `json:"publisher"`
}

// ParseCSL reads one CSL-JSON item, as doi.org returns for
// Accept: application/vnd.citationstyles.csl+json.
func ParseCSL(b []byte) (Meta, error) {
	var it cslItem
	if err := json.Unmarshal(b, &it); err != nil {
		return Meta{}, fmt.Errorf("reading citation data: %w", err)
	}
	m := Meta{
		DOI:   strings.ToLower(strings.TrimSpace(it.DOI)),
		Title: CleanText(string(it.Title)),
		Venue: CleanText(string(it.ContainerTitle)),
	}
	if m.Venue == "" {
		m.Venue = CleanText(it.Publisher)
	}
	for _, d := range []*cslDate{it.Issued, it.PublishedPrint, it.PublishedOnline, it.Created} {
		if y := d.year(); y != "" {
			m.Year = y
			break
		}
	}
	names := it.Author
	if len(names) == 0 {
		names = it.Editor
	}
	for _, n := range names {
		switch {
		case n.Family != "":
			m.Authors = append(m.Authors, Author{Family: CleanText(n.Family), Given: CleanText(n.Given)})
		case n.Literal != "":
			m.Authors = append(m.Authors, Author{Family: CleanText(n.Literal)})
		case n.Name != "":
			m.Authors = append(m.Authors, Author{Family: CleanText(n.Name)})
		}
	}
	if m.Title == "" {
		return m, fmt.Errorf("the citation data has no title")
	}
	return m, nil
}

// ---------- NCBI E-utilities esummary (PubMed and PMC) ----------

type esummary struct {
	Result map[string]json.RawMessage `json:"result"`
}

type esumDoc struct {
	Title           string `json:"title"`
	PubDate         string `json:"pubdate"`
	EPubDate        string `json:"epubdate"`
	FullJournalName string `json:"fulljournalname"`
	Source          string `json:"source"`
	Error           string `json:"error"`
	Authors         []struct {
		Name     string `json:"name"`
		AuthType string `json:"authtype"`
	} `json:"authors"`
	ArticleIDs []struct {
		IDType string `json:"idtype"`
		Value  string `json:"value"`
	} `json:"articleids"`
}

// ParseESummary reads an esummary.fcgi?retmode=json response for one id.
func ParseESummary(b []byte, id string) (Meta, error) {
	var es esummary
	if err := json.Unmarshal(b, &es); err != nil {
		return Meta{}, fmt.Errorf("reading PubMed data: %w", err)
	}
	raw, ok := es.Result[id]
	if !ok {
		return Meta{}, fmt.Errorf("PubMed has no record %s", id)
	}
	var d esumDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return Meta{}, fmt.Errorf("reading PubMed data: %w", err)
	}
	if d.Error != "" {
		return Meta{}, fmt.Errorf("PubMed: %s", d.Error)
	}
	m := Meta{
		Title: strings.TrimSuffix(CleanText(d.Title), "."),
		Venue: CleanText(d.FullJournalName),
		Year:  yearIn(d.PubDate),
	}
	if m.Venue == "" {
		m.Venue = CleanText(d.Source)
	}
	if m.Year == "" {
		m.Year = yearIn(d.EPubDate)
	}
	for _, a := range d.Authors {
		if a.AuthType != "" && a.AuthType != "Author" {
			continue
		}
		m.Authors = append(m.Authors, medlineName(a.Name))
	}
	for _, aid := range d.ArticleIDs {
		if aid.IDType == "doi" {
			m.DOI = DOIIn(aid.Value)
		}
	}
	if m.Title == "" {
		return m, fmt.Errorf("PubMed record %s has no title", id)
	}
	return m, nil
}

// medlineName splits "Smith JA" into family "Smith", given "JA". Names that
// do not end in initials (collective authors) are kept whole.
func medlineName(s string) Author {
	s = CleanText(s)
	i := strings.LastIndex(s, " ")
	if i < 0 {
		return Author{Family: s}
	}
	init := s[i+1:]
	if len(init) <= 3 && strings.ToUpper(init) == init && strings.IndexFunc(init, unicode.IsLetter) >= 0 {
		return Author{Family: s[:i], Given: init}
	}
	return Author{Family: s}
}

// ---------- citation_* meta tags on article pages ----------

var (
	metaTagRe = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	attrRe    = regexp.MustCompile(`(?is)([a-z_:.\-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// PageMeta reads the Highwire citation_* tags (used by Google Scholar and
// set by most publishers), with Dublin Core and PRISM as fallbacks.
// It reports ok=false when the page carries neither a DOI nor a title.
func PageMeta(page string) (m Meta, ok bool) {
	tags := map[string][]string{}
	for _, tag := range metaTagRe.FindAllString(page, -1) {
		var name, content string
		for _, a := range attrRe.FindAllStringSubmatch(tag, -1) {
			v := a[2] + a[3] + a[4]
			switch strings.ToLower(a[1]) {
			case "name", "property":
				name = strings.ToLower(strings.TrimSpace(v))
			case "content":
				content = v
			}
		}
		if name != "" && strings.TrimSpace(content) != "" {
			tags[name] = append(tags[name], html.UnescapeString(strings.TrimSpace(content)))
		}
	}
	first := func(names ...string) string {
		for _, n := range names {
			if vs := tags[n]; len(vs) > 0 {
				return vs[0]
			}
		}
		return ""
	}
	for _, n := range []string{"citation_doi", "prism.doi", "dc.identifier", "dc.identifier.doi", "bepress_citation_doi"} {
		for _, v := range tags[n] {
			if d := DOIIn(v); d != "" && m.DOI == "" {
				m.DOI = d
			}
		}
	}
	m.Title = CleanText(first("citation_title", "dc.title", "prism.title"))
	m.Venue = CleanText(first("citation_journal_title", "citation_conference_title", "citation_book_title",
		"prism.publicationname", "citation_publisher", "dc.publisher"))
	m.Year = yearIn(first("citation_publication_date", "citation_date", "citation_online_date",
		"citation_year", "prism.publicationdate", "dc.date", "dc.date.issued"))
	authors := tags["citation_author"]
	if len(authors) == 0 {
		authors = tags["dc.creator"]
	}
	for _, a := range authors {
		m.Authors = append(m.Authors, pageName(a))
	}
	return m, m.DOI != "" || m.Title != ""
}

// pageName reads "Smith, John" or "John Smith".
func pageName(s string) Author {
	s = CleanText(s)
	if i := strings.Index(s, ","); i >= 0 {
		return Author{Family: strings.TrimSpace(s[:i]), Given: strings.TrimSpace(s[i+1:])}
	}
	parts := strings.Fields(s)
	if len(parts) <= 1 {
		return Author{Family: s}
	}
	return Author{Family: parts[len(parts)-1], Given: strings.Join(parts[:len(parts)-1], " ")}
}

// ---------- text helpers ----------

var (
	tagRe   = regexp.MustCompile(`<[^>]+>`)
	spaceRe = regexp.MustCompile(`\s+`)
	yearRe  = regexp.MustCompile(`\b(1[5-9]\d\d|2\d\d\d)\b`)
)

// CleanText strips markup (Crossref titles carry <i>, <sub> and the like),
// decodes entities and collapses whitespace.
func CleanText(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func yearIn(s string) string { return yearRe.FindString(s) }

// ---------- citekeys ----------

// CitekeyBase is a Mendeley-style key, first author's family name then year
// ("Smith2020"), folded to ASCII letters. Mendeley Desktop makes keys the
// same way, so a paper added here often gets the key Mendeley will give it.
func CitekeyBase(m Meta) string {
	fam := ""
	if len(m.Authors) > 0 {
		fam = m.Authors[0].Family
	}
	var b strings.Builder
	for _, r := range foldASCII(fam) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		}
	}
	key := b.String()
	if key == "" {
		// No usable author: fall back to the first title word.
		for _, w := range strings.Fields(foldASCII(m.Title)) {
			var t strings.Builder
			for _, r := range w {
				if r < 128 && unicode.IsLetter(r) {
					t.WriteRune(r)
				}
			}
			if t.Len() > 0 {
				key = t.String()
				break
			}
		}
	}
	if key == "" {
		key = "paper"
	}
	return key + m.Year
}

var folds = map[rune]string{}

func init() {
	for plain, accented := range map[string]string{
		"a": "àáâãäåāăą", "A": "ÀÁÂÃÄÅĀĂĄ", "c": "çćčĉċ", "C": "ÇĆČĈĊ", "d": "ďđ", "D": "ĎĐ",
		"e": "èéêëēĕėęě", "E": "ÈÉÊËĒĔĖĘĚ", "g": "ğĝġģ", "G": "ĞĜĠĢ", "i": "ìíîïĩīĭįı", "I": "ÌÍÎÏĨĪĬĮİ",
		"l": "łĺļľ", "L": "ŁĹĻĽ", "n": "ñńņňŉ", "N": "ÑŃŅŇ", "o": "òóôõöøōŏő", "O": "ÒÓÔÕÖØŌŎŐ",
		"r": "ŕŗř", "R": "ŔŖŘ", "s": "śŝşš", "S": "ŚŜŞŠ", "t": "ţťŧ", "T": "ŢŤŦ",
		"u": "ùúûüũūŭůűų", "U": "ÙÚÛÜŨŪŬŮŰŲ", "y": "ýÿŷ", "Y": "ÝŸŶ", "z": "źżž", "Z": "ŹŻŽ",
		"ss": "ß", "ae": "æ", "AE": "Æ", "oe": "œ", "OE": "Œ", "th": "þ", "Th": "Þ",
	} {
		for _, r := range accented {
			folds[r] = plain
		}
	}
}

// foldASCII replaces common accented Latin letters with plain ones
// ("Müller" → "Muller", "Ødegård" → "Odegard"), as Mendeley does in keys.
func foldASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if f, ok := folds[r]; ok {
			b.WriteString(f)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// UniqueCitekey returns base, or base with a, b, … z, aa, ab … appended,
// whichever is first not taken.
func UniqueCitekey(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	for i := 0; ; i++ {
		k := base + suffix(i)
		if !taken(k) {
			return k
		}
	}
}

func suffix(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('a'+(i-1)%26)) + s
	}
	return s
}
