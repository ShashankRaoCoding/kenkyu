// Package cite formats citations and reference lists in the reference
// styles kenkyu offers. Documents, Word and PDF export and slide decks all
// format through it, so a citation reads the same everywhere.
//
// Styles are hand-coded rather than read from CSL: most people use one of a
// few, and each is a page of plain Go that can be read and fixed.
package cite

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Ref is one paper, with the library fields a style needs. Authors are
// "Family, Given; Family, Given", as BibTeX and the library keep them.
type Ref struct {
	Key     string `json:"key"`
	Authors string `json:"authors"`
	Year    string `json:"year"`
	Title   string `json:"title"`
	Venue   string `json:"venue"`
	DOI     string `json:"doi"`
}

// Run is a piece of a formatted reference. APA and Harvard set the journal
// name in italics; the numeric styles do not.
type Run struct {
	Text   string `json:"text"`
	Italic bool   `json:"italic,omitempty"`
}

// Item is one citation inside a group: [@Smith2020] or, with the author
// left out because the sentence names them, [-@Smith2020].
type Item struct {
	Key            string
	SuppressAuthor bool
}

// Style is one reference style.
type Style struct {
	Key     string // "apa", "harvard", "vancouver", "nlm"
	Name    string // shown in menus
	Numeric bool   // numbered by first appearance, listed in that order

	group func(s Style, items []Item, refs map[string]Ref, nums map[string]int) string
	bare  func(s Style, it Item, r Ref, ok bool, num int) string // @Key in running text
	entry func(r Ref, num int) []Run
}

var styles = []Style{apa, harvard, vancouver, nlm}

// Styles lists every style, in menu order.
func Styles() []Style { return append([]Style(nil), styles...) }

// Default is the style used when none is chosen.
var Default = apa

// Lookup finds a style by key, falling back to the default.
func Lookup(key string) (Style, bool) {
	for _, s := range styles {
		if s.Key == strings.ToLower(strings.TrimSpace(key)) {
			return s, true
		}
	}
	return Default, false
}

// Group formats one citation group, such as [@Smith2020; @Doe2019]. nums
// gives each key's number in numeric styles and may be nil otherwise.
func (s Style) Group(items []Item, refs map[string]Ref, nums map[string]int) string {
	return s.group(s, items, refs, nums)
}

// Entry formats one reference-list entry. num is its number in numeric
// styles and is ignored otherwise.
func (s Style) Entry(r Ref, num int) []Run { return s.entry(r, num) }

// EntryText is Entry as plain text.
func (s Style) EntryText(r Ref, num int) string {
	var b strings.Builder
	for _, run := range s.entry(r, num) {
		b.WriteString(run.Text)
	}
	return b.String()
}

// Number gives each key a number in order of first appearance.
func Number(keys []string) map[string]int {
	nums := map[string]int{}
	for _, k := range keys {
		if _, ok := nums[k]; !ok {
			nums[k] = len(nums) + 1
		}
	}
	return nums
}

// Order puts the cited papers in reference-list order: by number in
// numeric styles, else by first author's family name, then year, then title.
// Keys not in refs are left out.
func (s Style) Order(cited []string, refs map[string]Ref) []Ref {
	seen := map[string]bool{}
	var out []Ref
	for _, k := range cited {
		if r, ok := refs[k]; ok && !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	if !s.Numeric {
		sort.SliceStable(out, func(i, j int) bool {
			a, b := strings.ToLower(FirstFamily(out[i].Authors)), strings.ToLower(FirstFamily(out[j].Authors))
			if a != b {
				return a < b
			}
			if out[i].Year != out[j].Year {
				return out[i].Year < out[j].Year
			}
			return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
		})
	}
	return out
}

// ---------- Markdown ----------

var (
	groupRE = regexp.MustCompile(`\[([^\]\n]*@[^\]\n]*)\]`)
	keyRE   = regexp.MustCompile(`(?m)(?:^|[^\w])(-?)@([\w:.#$%&\-+?<>~/]+)`)
	bareRE  = regexp.MustCompile(`(^|[^\w])(-?)@([\w:.#$%&\-+?<>~/]+)`)
)

// ParseGroup reads the inside of a citation group, "@a; -@b", into items.
func ParseGroup(inside string) []Item {
	var items []Item
	for _, part := range strings.Split(inside, ";") {
		m := keyRE.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		items = append(items, Item{Key: m[2], SuppressAuthor: m[1] == "-"})
	}
	return items
}

// CitedKeys lists the keys cited in Markdown, in order of first appearance.
func CitedKeys(markdown string) []string {
	var keys []string
	for _, m := range keyRE.FindAllStringSubmatch(markdown, -1) {
		keys = append(keys, m[2])
	}
	nums := Number(keys)
	out := make([]string, len(nums))
	for k, n := range nums {
		out[n-1] = k
	}
	return out
}

// Known keeps the keys that are in refs, in order. Numeric styles number
// only these, so a missing paper does not use up a number.
func Known(keys []string, refs map[string]Ref) []string {
	var out []string
	for _, k := range keys {
		if _, ok := refs[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// RenderMarkdown replaces Pandoc-style citations, [@Smith2020] and bare
// @Smith2020, with formatted in-text citations. Numeric styles number keys
// in order of first appearance in the text.
func (s Style) RenderMarkdown(markdown string, refs map[string]Ref) string {
	var nums map[string]int
	if s.Numeric {
		nums = Number(Known(CitedKeys(markdown), refs))
	}
	markdown = groupRE.ReplaceAllStringFunc(markdown, func(g string) string {
		items := ParseGroup(groupRE.FindStringSubmatch(g)[1])
		if len(items) == 0 {
			return g
		}
		return s.group(s, items, refs, nums)
	})
	return bareRE.ReplaceAllStringFunc(markdown, func(g string) string {
		m := bareRE.FindStringSubmatch(g)
		it := Item{Key: m[3], SuppressAuthor: m[2] == "-"}
		r, ok := refs[it.Key]
		return m[1] + s.bare(s, it, r, ok, nums[it.Key])
	})
}

// ---------- names ----------

// Names splits "Family, Given; Family, Given" into names.
func Names(authors string) []string {
	var names []string
	for _, n := range strings.Split(authors, ";") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	return names
}

// Family is a name's family name: before the comma, else the last word.
func Family(name string) string {
	name = strings.TrimSpace(name)
	if fam, _, ok := strings.Cut(name, ","); ok {
		if fam = strings.TrimSpace(fam); fam != "" {
			return fam
		}
	}
	if f := strings.Fields(name); len(f) > 1 {
		return f[len(f)-1]
	}
	return name
}

// FirstFamily is the first author's family name, or "Unknown".
func FirstFamily(authors string) string {
	names := Names(authors)
	if len(names) == 0 {
		return "Unknown"
	}
	return Family(names[0])
}

// split returns a name's family name and its given names' initials, each
// followed by sep ("J. A." with sep ". ", or "JA" with sep "").
func split(name, sep string) (family, initials string) {
	fam, given, ok := strings.Cut(name, ",")
	if !ok {
		f := strings.Fields(name)
		if len(f) < 2 {
			return strings.TrimSpace(name), ""
		}
		fam, given = f[len(f)-1], strings.Join(f[:len(f)-1], " ")
	}
	var b strings.Builder
	for _, part := range strings.FieldsFunc(given, func(r rune) bool { return r == ' ' || r == '.' || r == '-' }) {
		b.WriteString(strings.ToUpper(string([]rune(part)[:1])) + sep)
	}
	return strings.TrimSpace(fam), strings.TrimSpace(b.String())
}

func year(y string) string {
	if y = strings.TrimSpace(y); y == "" {
		return "n.d."
	}
	return y
}

func doiOf(d string) string {
	d = strings.TrimSpace(d)
	for _, p := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "doi:"} {
		d = strings.TrimPrefix(d, p)
	}
	return d
}

// runs builds an entry whose middle part, the journal, is set in italics.
func runs(before, venue, after string) []Run {
	out := []Run{}
	if before != "" {
		out = append(out, Run{Text: before})
	}
	if venue != "" {
		out = append(out, Run{Text: venue, Italic: true})
	}
	if after != "" {
		out = append(out, Run{Text: after})
	}
	return out
}

// compress writes numbers as ranges: 1, 2, 3, 5 -> "1–3,5".
func compress(ns []int) string {
	sort.Ints(ns)
	var parts []string
	for i := 0; i < len(ns); {
		j := i
		for j+1 < len(ns) && ns[j+1] == ns[j]+1 {
			j++
		}
		switch {
		case j == i:
			parts = append(parts, strconv.Itoa(ns[i]))
		case j == i+1:
			parts = append(parts, strconv.Itoa(ns[i]), strconv.Itoa(ns[j]))
		default:
			parts = append(parts, strconv.Itoa(ns[i])+"–"+strconv.Itoa(ns[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}
