package ui

import (
	"fmt"
	"html/template"
	"net/url"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/claims"
	"github.com/ShashankRaoCoding/kenrei/app/counts"
	"github.com/ShashankRaoCoding/kenrei/challenge"
	"github.com/ShashankRaoCoding/kenrei/search"
	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// funcs are what templates can call: how things read on the page, no more.
var funcs = template.FuncMap{
	"highlight":  search.HighlightHTML,
	"linkTypes":  func() []string { return store.LinkTypes },
	"groupLinks": claims.GroupLinks,
	"citekeys": func(ls []store.Link) string {
		keys := make([]string, 0, len(ls))
		for _, l := range ls {
			keys = append(keys, l.Paper.Citekey)
		}
		return strings.Join(keys, ", ")
	},
	// supporting is a claim's papers, less any that contradict the sentence
	// or were judged to say nothing about it.
	"supporting": func(papers []claims.Labelled) []store.Link {
		var out []store.Link
		for _, p := range papers {
			if p.Answer == "" || p.Answer == stance.Supports {
				out = append(out, p.Links...)
			}
		}
		return out
	},
	"slug": func(s string) string { return strings.ReplaceAll(s, " ", "-") },
	"plural": func(n int, one, many string) string {
		return fmt.Sprintf("%d %s", n, map[bool]string{true: one, false: many}[n == 1])
	},
	"short": func(s string, n int) string {
		r := []rune(s)
		if len(r) <= n {
			return s
		}
		return string(r[:n-1]) + "…"
	},
	"firstAuthor": func(authors string) string {
		first := strings.TrimSpace(strings.SplitN(authors, ";", 2)[0])
		if strings.Contains(authors, ";") {
			return strings.SplitN(first, ",", 2)[0] + " et al."
		}
		return strings.SplitN(first, ",", 2)[0]
	},
	"query":      url.QueryEscape,
	"evidence":   challenge.EvidenceHTML,
	"join":       strings.Join,
	"countModes": func() []counts.Mode { return counts.Modes },
	"modeLabel":  counts.ModeLabel,
	"bar": func(pct float64) template.CSS { // width of a ratio bar
		return template.CSS(fmt.Sprintf("width: %.1f%%", pct))
	},
}
