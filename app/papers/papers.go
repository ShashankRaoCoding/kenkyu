// Package papers is what kenrei does with papers: filling one in from a
// link, a web page or a PubMed id, and adding it to the library once.
package papers

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/ShashankRaoCoding/kenrei/app/claims"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/cite"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/store"
)

const lookupTimeout = 30 * time.Second

// Detail is a paper and every claim it bears on.
type Detail struct {
	Paper  store.Paper
	Groups []claims.LinkGroup
	Total  int
}

// Open gathers a paper's page.
func Open(st *store.Store, id int64) (Detail, error) {
	p, err := st.PaperByID(id)
	if err != nil {
		return Detail{}, err
	}
	links, err := st.LinksForPaper(id)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Paper: p, Groups: claims.GroupLinks(links), Total: len(links)}, nil
}

// Add saves a new paper and returns it as stored. A paper whose DOI is
// already in the library gives a *lookup.DuplicateError.
func Add(st *store.Store, p store.Paper) (store.Paper, error) {
	if err := lookup.AddPaper(st, p); err != nil {
		return p, err
	}
	return st.PaperByCitekey(p.Citekey)
}

var pmid = regexp.MustCompile(`^\d{1,9}$`)

// ValidPMID reports whether s looks like a PubMed id.
func ValidPMID(s string) bool { return pmid.MatchString(s) }

// ByPMID returns the library's paper for a PubMed record, adding it first
// (added is true) if its DOI is not in the library yet.
func ByPMID(ctx context.Context, st *store.Store, res *lookup.Resolver, id string) (p store.Paper, added bool, err error) {
	if !ValidPMID(id) {
		return store.Paper{}, false, problem.New(problem.Invalid, "That is not a PMID.")
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	m, err := res.Resolve(ctx, lookup.Ref{Kind: lookup.KindPMID, ID: id})
	if err != nil {
		return store.Paper{}, false, err
	}
	p = lookup.ToPaper(st, m)
	err = lookup.AddPaper(st, p)
	var dup *lookup.DuplicateError
	switch {
	case errors.As(err, &dup):
		return dup.Existing, false, nil
	case err != nil:
		return store.Paper{}, false, fmt.Errorf("adding PMID %s: %w", id, err)
	}
	p, err = st.PaperByCitekey(p.Citekey)
	return p, true, err
}

// WithDOI returns the library's paper with this DOI, or nil.
func WithDOI(st *store.Store, doi string) *store.Paper {
	if doi == "" {
		return nil
	}
	same, err := st.PapersByDOI(doi)
	if err != nil || len(same) == 0 {
		return nil
	}
	return &same[0]
}

// Refs returns every paper in the library, ready to be cited.
func Refs(st *store.Store) ([]cite.Ref, error) {
	ps, err := st.Papers("", 0)
	if err != nil {
		return nil, err
	}
	out := make([]cite.Ref, 0, len(ps))
	for _, p := range ps {
		out = append(out, cite.Ref{Key: p.Citekey, Authors: p.Authors, Year: p.Year, Title: p.Title, Venue: p.Venue, DOI: p.DOI})
	}
	return out, nil
}
