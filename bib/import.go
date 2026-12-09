package bib

import (
	"fmt"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/store"
)

// ToPaper maps a BibTeX entry onto kenkyu's Paper.
func ToPaper(e Entry) store.Paper {
	venue := e.Get("journal")
	for _, f := range []string{"journaltitle", "booktitle", "publisher", "school", "institution"} {
		if venue != "" {
			break
		}
		venue = e.Get(f)
	}
	year := Clean(e.Get("year"))
	if year == "" && len(e.Get("date")) >= 4 {
		year = e.Get("date")[:4] // biblatex
	}
	return store.Paper{
		Citekey: e.Key,
		DOI:     NormaliseDOI(e.Get("doi")),
		Title:   Clean(e.Get("title")),
		Authors: FormatAuthors(Authors(e.Get("author"))),
		Year:    year,
		Venue:   Clean(venue),
	}
}

// Report summarises one import.
type Report struct {
	Added, Updated int
	Errors         []string
	// A DOI already in the library under a different citekey. kenkyu does
	// not merge or re-key these; they are listed so you can decide.
	DOIClashes []string
}

func (r Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d added, %d updated", r.Added, r.Updated)
	if len(r.Errors) > 0 {
		fmt.Fprintf(&b, ", %d entries could not be read", len(r.Errors))
	}
	if len(r.DOIClashes) > 0 {
		fmt.Fprintf(&b, ", %d DOI clashes", len(r.DOIClashes))
	}
	return b.String()
}

// Import parses src and upserts every entry by citekey, in one transaction.
func Import(st *store.Store, src string) (Report, error) {
	var rep Report
	entries, errs := Parse(src)
	for _, e := range errs {
		rep.Errors = append(rep.Errors, e.Error())
	}
	tx, err := st.Begin()
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()
	for _, e := range entries {
		p := ToPaper(e)
		if p.DOI != "" {
			others, err := tx.PapersByDOI(p.DOI)
			if err != nil {
				return rep, err
			}
			for _, o := range others {
				if o.Citekey != p.Citekey {
					rep.DOIClashes = append(rep.DOIClashes,
						fmt.Sprintf("%s: DOI %s is already in the library as %s", p.Citekey, p.DOI, o.Citekey))
				}
			}
		}
		created, err := tx.UpsertPaper(p)
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", e.Key, err))
			continue
		}
		if created {
			rep.Added++
		} else {
			rep.Updated++
		}
	}
	return rep, tx.Commit()
}
