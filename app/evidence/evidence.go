// Package evidence is the devil's advocate: it looks in PubMed for papers
// that argue against a claim. Nothing is saved until the user links one.
package evidence

import (
	"context"
	"time"

	"github.com/ShashankRaoCoding/kenrei/app/papers"
	"github.com/ShashankRaoCoding/kenrei/challenge"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/store"
)

const searchTimeout = 60 * time.Second

// Against is what PubMed holds against a claim.
type Against struct {
	Claim  store.Claim
	Report challenge.Report
	Rows   []Row
	Err    string // why the search failed, to show in place of results
}

// Row is one PubMed result, with what the library knows of the paper.
type Row struct {
	challenge.Result
	Existing *store.Paper // already in the library (same DOI)
	LinkedAs string       // link type, when Existing is already linked to this claim
}

// Blank is the page before the search has run: the claim, and the terms or
// the user's own query it will be searched with.
func Blank(c store.Claim, query string) Against {
	return Against{Claim: c, Report: challenge.Report{Terms: challenge.Terms(c.Text), Query: query}}
}

// Find searches PubMed for evidence against a claim. An empty query means
// one built from the claim.
func Find(ctx context.Context, st *store.Store, client *challenge.Client, c store.Claim, query string) (Against, error) {
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	rep, err := client.Challenge(ctx, c.Text, query)
	a := Against{Claim: c, Report: rep}
	if err != nil {
		a.Err = err.Error()
		return a, nil
	}
	a.Rows, err = rows(st, c.ID, rep.Results)
	return a, err
}

func rows(st *store.Store, claimID int64, results []challenge.Result) ([]Row, error) {
	links, err := st.LinksForClaims(claimID)
	if err != nil {
		return nil, err
	}
	linkedAs := map[int64]string{}
	for _, l := range links[claimID] {
		linkedAs[l.PaperID] = l.Type
	}
	var out []Row
	for _, res := range results {
		row := Row{Result: res, Existing: papers.WithDOI(st, res.Meta.DOI)}
		if row.Existing != nil {
			row.LinkedAs = linkedAs[row.Existing.ID]
		}
		out = append(out, row)
	}
	return out, nil
}

// Linked is the outcome of linking a PubMed paper to a claim.
type Linked struct {
	Paper store.Paper
	Type  string
	Added bool // the paper was new to the library
	Err   string
}

// Link adds a PubMed paper (if it is new) and links it to the claim. The
// metadata is fetched again from PubMed by PMID rather than trusted from the
// page, the same way "Add a paper" does it.
func Link(ctx context.Context, st *store.Store, res *lookup.Resolver, claimID int64, pmid, linkType, quote string) Linked {
	l := Linked{Type: linkType}
	if !store.ValidLinkType(linkType) || !papers.ValidPMID(pmid) {
		l.Err = "Choose a link type."
		return l
	}
	p, added, err := papers.ByPMID(ctx, st, res, pmid)
	if err != nil {
		l.Err = err.Error()
		return l
	}
	l.Paper, l.Added = p, added
	if err := st.AddLink(store.Link{ClaimID: claimID, PaperID: p.ID, Type: linkType, Quote: quote}); err != nil {
		l.Err = err.Error()
	}
	return l
}
