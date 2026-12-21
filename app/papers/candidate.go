package papers

import (
	"context"

	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Candidate is a paper on the "Add a paper" form: filled in for the user to
// check, and not yet saved.
type Candidate struct {
	Link     string
	Paper    store.Paper
	Found    bool         // filled from a lookup
	Source   string       // where the lookup found it
	Existing *store.Paper // the library already has it
	Err      string
}

// FromLink looks up a DOI, an id or a link. A DOI already in the library is
// spotted before going online.
func FromLink(ctx context.Context, st *store.Store, res *lookup.Resolver, link string) Candidate {
	c := Candidate{Link: link}
	ref, err := lookup.ParseRef(link)
	if err != nil {
		c.Err = err.Error()
		return c
	}
	if ref.Kind == lookup.KindDOI {
		if c.Existing = WithDOI(st, ref.ID); c.Existing != nil {
			return c
		}
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	m, err := res.Resolve(ctx, ref)
	c.fill(st, m, err)
	if c.Existing != nil || err == nil {
		return c
	}
	c.Err = "Could not look that up: " + err.Error() + "."
	if ref.Kind == lookup.KindURL || m.Title == "" {
		c.Paper.Citekey = "" // no author or year to build one from
	}
	return c
}

// FromPage reads the meta tags the "+ kenrei" bookmarklet sent for the page
// at link. If they hold nothing usable, it looks the address up instead.
func FromPage(ctx context.Context, st *store.Store, res *lookup.Resolver, link, meta string) Candidate {
	pm, ok := lookup.PageMeta(meta)
	if !ok {
		return FromLink(ctx, st, res, link)
	}
	c := Candidate{Link: link}
	if c.Existing = WithDOI(st, pm.DOI); c.Existing != nil {
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	m, err := res.FromPage(ctx, link, meta)
	c.fill(st, m, err)
	if c.Existing == nil && err != nil {
		c.Err = err.Error() + "."
	}
	return c
}

// fill takes what a lookup returned. Even a failed one may know the DOI.
func (c *Candidate) fill(st *store.Store, m lookup.Meta, err error) {
	if c.Existing = WithDOI(st, m.DOI); c.Existing != nil {
		return
	}
	c.Paper = lookup.ToPaper(st, m)
	if err == nil {
		c.Found, c.Source = true, m.Source
	}
}
