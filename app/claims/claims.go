// Package claims is what kenrei does with claims: adding them, linking
// papers to them, and gathering what a claim's page shows.
package claims

import (
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Evidence is the paper a claim rests on, as typed into a form. There is no
// link type to choose: a claim is written from its paper, and whether that
// supports a sentence is judged when the sentence is written (see Suggest).
type Evidence struct {
	Paper string // citekey
	Page  string
	Quote string
}

// Detail is a claim with the papers behind it, and every paper in the
// library to pick another from.
type Detail struct {
	Claim  store.Claim
	Links  []store.Link
	Papers []store.Paper
}

// Open gathers a claim's page.
func Open(st *store.Store, id int64) (Detail, error) {
	c, err := st.ClaimByID(id)
	if err != nil {
		return Detail{}, err
	}
	links, err := st.LinksForClaims(id)
	if err != nil {
		return Detail{}, err
	}
	papers, err := st.Papers("", 0)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Claim: c, Links: links[id], Papers: papers}, nil
}

// Create saves a claim and, when ev names a paper, links the two. Either
// both are saved or neither is.
func Create(st *store.Store, text, tags string, ev Evidence) (int64, error) {
	paper, err := checkNew(st, text, ev)
	if err != nil {
		return 0, err
	}
	tx, err := st.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := tx.CreateClaim(store.Claim{Text: text, Tags: tags})
	if err != nil {
		return 0, problem.From(problem.Invalid, err)
	}
	if paper.ID != 0 {
		if err := tx.AddLink(link(id, paper.ID, ev)); err != nil {
			return 0, problem.From(problem.Invalid, err)
		}
	}
	return id, tx.Commit()
}

// checkNew finds what is wrong with a new claim before anything is saved,
// and returns the paper ev names (the zero Paper when it names none).
func checkNew(st *store.Store, text string, ev Evidence) (store.Paper, error) {
	if text == "" {
		return store.Paper{}, problem.New(problem.Invalid, "Type the claim.")
	}
	if ev.Paper == "" {
		return store.Paper{}, nil
	}
	p, err := st.PaperByCitekey(ev.Paper)
	if err != nil {
		return p, problem.New(problem.Invalid, "No paper with citekey %q. Import it first, or leave the paper empty.", ev.Paper)
	}
	return p, nil
}

// AddEvidence links a paper to an existing claim, and returns the evidence as
// saved, with the paper's own citekey. A paper that is already linked keeps
// its link type, so one on record as contradicting the claim still does.
func AddEvidence(st *store.Store, claimID int64, ev Evidence) (Evidence, error) {
	p, err := st.PaperByCitekey(ev.Paper)
	if err != nil {
		return ev, problem.New(problem.Invalid, "No paper with citekey %q.", ev.Paper)
	}
	ev.Paper = p.Citekey
	l := link(claimID, p.ID, ev)
	links, err := st.LinksForClaims(claimID)
	if err != nil {
		return ev, err
	}
	for _, old := range links[claimID] {
		if old.PaperID == p.ID {
			l.Type = old.Type
		}
	}
	return ev, st.AddLink(l)
}

func link(claimID, paperID int64, ev Evidence) store.Link {
	return store.Link{ClaimID: claimID, PaperID: paperID, Type: "supports", Page: ev.Page, Quote: ev.Quote}
}
