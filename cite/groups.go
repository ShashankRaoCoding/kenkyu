package cite

// Groups formats a list of citation groups in one go, for pages that lay
// out text themselves, such as slide decks. The groups are the insides of
// [@Smith2020; @Doe2019], given in reading order, so numeric styles number
// papers by their first appearance across every group.
//
// The result gives each group's in-text string, each cited paper's number
// and reference-list entry, the order a full reference list takes, and the
// keys that are not in the library.
type Rendered struct {
	Style   StyleInfo         `json:"style"`
	InText  []string          `json:"inText"`  // one per group, in the order given
	Refs    map[string]RefOut `json:"refs"`    // by citekey, cited papers only
	Order   []string          `json:"order"`   // reference-list order of the cited papers
	Missing []string          `json:"missing"` // cited keys not in the library, first appearance order
}

// StyleInfo describes a style for a page's menus and layout.
type StyleInfo struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Numeric bool   `json:"numeric"`
}

// RefOut is one reference-list entry.
type RefOut struct {
	Num  int   `json:"num,omitempty"`
	Runs []Run `json:"runs"`
}

// Info describes the style.
func (s Style) Info() StyleInfo { return StyleInfo{Key: s.Key, Name: s.Name, Numeric: s.Numeric} }

// RenderGroups formats groups against refs.
func (s Style) RenderGroups(groups []string, refs map[string]Ref) Rendered {
	parsed := make([][]Item, len(groups))
	var keys []string
	for i, g := range groups {
		parsed[i] = ParseGroup(g)
		for _, it := range parsed[i] {
			keys = append(keys, it.Key)
		}
	}
	all := Number(keys) // every key, first appearance first
	ordered := make([]string, len(all))
	for k, n := range all {
		ordered[n-1] = k
	}
	known := Known(ordered, refs)

	var nums map[string]int
	if s.Numeric {
		nums = Number(known)
	}
	out := Rendered{
		Style:   s.Info(),
		InText:  make([]string, len(groups)),
		Refs:    map[string]RefOut{},
		Order:   []string{},
		Missing: []string{},
	}
	for i, items := range parsed {
		if len(items) == 0 {
			out.InText[i] = "[" + groups[i] + "]"
			continue
		}
		out.InText[i] = s.Group(items, refs, nums)
	}
	for _, r := range s.Order(known, refs) {
		out.Order = append(out.Order, r.Key)
		out.Refs[r.Key] = RefOut{Num: nums[r.Key], Runs: s.Entry(r, nums[r.Key])}
	}
	for _, k := range ordered {
		if _, ok := refs[k]; !ok {
			out.Missing = append(out.Missing, k)
		}
	}
	return out
}
