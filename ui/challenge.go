package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenkyu/challenge"
	"github.com/ShashankRaoCoding/kenkyu/lookup"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

// The devil's advocate: on a claim's page, look in PubMed for papers that
// argue against the claim. Nothing is saved until the user links a paper.

type challengeData struct {
	Claim  store.Claim
	Report challenge.Report
	Rows   []challengeRow
	Err    string
}

type challengeRow struct {
	challenge.Result
	Existing *store.Paper // already in the library (same DOI)
	LinkedAs string       // link type, when Existing is already linked to this claim
}

func (u *UI) challengePage(w http.ResponseWriter, r *http.Request) {
	c, ok := u.claimFromPath(w, r)
	if !ok {
		return
	}
	u.render(w, r, "challenge", "claims", "Evidence against", challengeData{Claim: c, Report: challenge.Report{
		Terms: challenge.Terms(c.Text), Query: r.URL.Query().Get("q"),
	}})
}

func (u *UI) challengeResults(w http.ResponseWriter, r *http.Request) {
	c, ok := u.claimFromPath(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	d := challengeData{Claim: c}
	rep, err := u.pubmed.Challenge(ctx, c.Text, r.URL.Query().Get("q"))
	d.Report = rep
	if err != nil {
		d.Err = err.Error()
		u.partial(w, "challenge", "challenge_results", d)
		return
	}
	links, err := u.st.LinksForClaims(c.ID)
	if err != nil {
		u.fail(w, err)
		return
	}
	linked := map[int64]string{}
	for _, l := range links[c.ID] {
		linked[l.PaperID] = l.Type
	}
	for _, res := range rep.Results {
		row := challengeRow{Result: res}
		if res.Meta.DOI != "" {
			if same, err := u.st.PapersByDOI(res.Meta.DOI); err == nil && len(same) > 0 {
				row.Existing = &same[0]
				row.LinkedAs = linked[same[0].ID]
			}
		}
		d.Rows = append(d.Rows, row)
	}
	u.partial(w, "challenge", "challenge_results", d)
}

type challengeLinked struct {
	Paper store.Paper
	Type  string
	Added bool // the paper was new to the library
	Err   string
}

var pmidOnly = regexp.MustCompile(`^\d{1,9}$`)

// challengeLink adds a PubMed paper (if it is new) and links it to the claim.
// Metadata is fetched again from PubMed by PMID rather than taken from the
// form, the same way "Add a paper" does it.
func (u *UI) challengeLink(w http.ResponseWriter, r *http.Request) {
	c, ok := u.claimFromPath(w, r)
	if !ok {
		return
	}
	d := challengeLinked{Type: r.FormValue("type")}
	pmid := strings.TrimSpace(r.FormValue("pmid"))
	if !store.ValidLinkType(d.Type) || !pmidOnly.MatchString(pmid) {
		d.Err = "Choose a link type."
		u.partial(w, "challenge", "challenge_linked", d)
		return
	}
	p, added, err := u.paperForPMID(r.Context(), pmid)
	if err != nil {
		d.Err = err.Error()
		u.partial(w, "challenge", "challenge_linked", d)
		return
	}
	d.Paper, d.Added = p, added
	if err := u.st.AddLink(store.Link{ClaimID: c.ID, PaperID: p.ID, Type: d.Type, Quote: r.FormValue("quote")}); err != nil {
		d.Err = err.Error()
	}
	u.partial(w, "challenge", "challenge_linked", d)
}

// paperForPMID returns the library's paper for a PubMed record, adding it
// first if its DOI is not in the library yet.
func (u *UI) paperForPMID(ctx context.Context, pmid string) (store.Paper, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	m, err := u.res.Resolve(ctx, lookup.Ref{Kind: lookup.KindPMID, ID: pmid})
	if err != nil {
		return store.Paper{}, false, err
	}
	p := lookup.ToPaper(u.st, m)
	err = lookup.AddPaper(u.st, p)
	var dup *lookup.DuplicateError
	switch {
	case errors.As(err, &dup):
		return dup.Existing, false, nil
	case err != nil:
		return store.Paper{}, false, fmt.Errorf("adding PMID %s: %w", pmid, err)
	}
	saved, err := u.st.PaperByCitekey(p.Citekey)
	return saved, true, err
}

func (u *UI) claimFromPath(w http.ResponseWriter, r *http.Request) (store.Claim, bool) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return store.Claim{}, false
	}
	c, err := u.st.ClaimByID(id)
	if err != nil {
		u.fail(w, err)
		return store.Claim{}, false
	}
	return c, true
}
