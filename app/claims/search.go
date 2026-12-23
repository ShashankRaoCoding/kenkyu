package claims

import (
	"github.com/ShashankRaoCoding/kenrei/search"
	"github.com/ShashankRaoCoding/kenrei/store"
)

const maxHits = 10

// Matches is the claims that fit a sentence, best first.
type Matches struct {
	Query      search.Query
	Hits       []Hit
	Err        string // why the search failed, to show in place of results
	Unlabelled bool   // labels were wanted, but tenbin could not give them
}

// Hit is one claim found, with its papers grouped by label (see Suggest).
type Hit struct {
	store.Hit
	Papers []Labelled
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
	for _, h := range hits {
		m.Hits = append(m.Hits, Hit{Hit: h})
	}
	return m
}
