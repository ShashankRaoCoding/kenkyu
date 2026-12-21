package counts

import (
	"strconv"

	"github.com/ShashankRaoCoding/kenrei/app/papers"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// maxShown is how many papers the page lists.
const maxShown = 200

// Selection is the papers of a count that mention what the page is showing.
type Selection struct {
	Show    string // "any", "all" or a keyword's index
	Label   string // what Show means, for the heading
	Papers  []Row
	Matched int // papers that fit Show, of which Papers holds the first maxShown
}

// Row is a counted paper, with the library's copy if there is one.
type Row struct {
	Paper
	Existing *store.Paper
}

// Select picks a finished run's papers to show. A run that has not finished
// has none.
func Select(st *store.Store, run store.CountRun, show string) (Selection, error) {
	if run.Status != "done" {
		return Selection{Show: show}, nil
	}
	ps, err := parsePapers(run)
	if err != nil {
		return Selection{}, err
	}
	s := choose(run.Keywords, ps, show)
	for i := range s.Papers {
		s.Papers[i].Existing = papers.WithDOI(st, s.Papers[i].DOI)
	}
	return s, nil
}

// choose keeps the papers that mention the chosen keyword (or any, or all of
// them).
func choose(keywords []string, ps []Paper, show string) Selection {
	s, fits := filter(keywords, show)
	for _, p := range ps {
		if !p.Searched || len(p.Hits) != len(keywords) || !fits(p.Hits) {
			continue
		}
		s.Matched++
		if len(s.Papers) < maxShown {
			s.Papers = append(s.Papers, Row{Paper: p})
		}
	}
	return s
}

// filter reads show, falling back to "any", and returns the test it means.
func filter(keywords []string, show string) (Selection, func(hits []bool) bool) {
	if show == "all" {
		return Selection{Show: "all", Label: "all the keywords"}, allOf
	}
	if i, err := strconv.Atoi(show); err == nil && i >= 0 && i < len(keywords) {
		return Selection{Show: show, Label: keywords[i]}, func(hits []bool) bool { return hits[i] }
	}
	if len(keywords) == 1 {
		return Selection{Show: "any", Label: keywords[0]}, anyOf
	}
	return Selection{Show: "any", Label: "any keyword"}, anyOf
}

func anyOf(hits []bool) bool {
	for _, h := range hits {
		if h {
			return true
		}
	}
	return false
}

func allOf(hits []bool) bool {
	for _, h := range hits {
		if !h {
			return false
		}
	}
	return true
}
