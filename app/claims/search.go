package claims

import (
	"github.com/ShashankRaoCoding/kenrei/search"
	"github.com/ShashankRaoCoding/kenrei/store"
)

const maxHits = 10

// Matches is the claims that fit a sentence, best first.
type Matches struct {
	Query search.Query
	Hits  []store.Hit
	Err   string // why the search failed, to show in place of results
}

// Search finds the claims closest to a sentence.
func Search(st *store.Store, sentence string) Matches {
	m := Matches{Query: search.Parse(sentence)}
	if m.Query.Match == "" {
		return m
	}
	hits, err := st.Search(m.Query.Match, maxHits)
	if err != nil {
		m.Err = err.Error()
	}
	m.Hits = hits
	return m
}
