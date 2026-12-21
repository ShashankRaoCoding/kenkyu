package claims

import "github.com/ShashankRaoCoding/kenrei/store"

// LinkGroup is the links of one type, for "grouped by link type" views.
type LinkGroup struct {
	Type  string
	Links []store.Link
}

// GroupLinks sorts links into store.LinkTypes order, leaving empty types out.
func GroupLinks(ls []store.Link) []LinkGroup {
	var out []LinkGroup
	for _, t := range store.LinkTypes {
		g := LinkGroup{Type: t}
		for _, l := range ls {
			if l.Type == t {
				g.Links = append(g.Links, l)
			}
		}
		if len(g.Links) > 0 {
			out = append(out, g)
		}
	}
	return out
}
