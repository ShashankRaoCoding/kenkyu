package lookup

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ShashankRaoCoding/kensen/store"
)

// ToPaper turns lookup results into a paper for st, with a citekey that is
// not yet taken there.
func ToPaper(st *store.Store, m Meta) store.Paper {
	key := UniqueCitekey(CitekeyBase(m), func(k string) bool {
		_, err := st.PaperByCitekey(k)
		return !errors.Is(err, store.ErrNotFound)
	})
	return store.Paper{
		Citekey: key,
		DOI:     m.DOI,
		Title:   m.Title,
		Authors: m.AuthorString(),
		Year:    m.Year,
		Venue:   m.Venue,
	}
}

// DuplicateError means the paper's DOI is already in the library.
type DuplicateError struct{ Existing store.Paper }

func (e *DuplicateError) Error() string {
	return fmt.Sprintf("this paper is already in the library as %s", e.Existing.Citekey)
}

// ValidCitekey reports why key cannot be a BibTeX citekey, or nil.
func ValidCitekey(key string) error {
	if key == "" {
		return errors.New("give the paper a citekey")
	}
	if i := strings.IndexAny(key, " \t\n,{}()\"'#%=\\~"); i >= 0 {
		return fmt.Errorf("a citekey cannot contain %q", key[i])
	}
	return nil
}

// AddPaper saves a new paper. It refuses a citekey that is taken and a DOI
// that is already in the library (returning *DuplicateError), so adding
// from a link never changes a paper you already have.
func AddPaper(st *store.Store, p store.Paper) error {
	p.Citekey = strings.TrimSpace(p.Citekey)
	p.DOI = DOIIn(p.DOI)
	if err := ValidCitekey(p.Citekey); err != nil {
		return err
	}
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("give the paper a title")
	}
	tx, err := st.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.PaperByCitekey(p.Citekey); err == nil {
		return fmt.Errorf("citekey %s is already taken", p.Citekey)
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if p.DOI != "" {
		same, err := tx.PapersByDOI(p.DOI)
		if err != nil {
			return err
		}
		if len(same) > 0 {
			return &DuplicateError{Existing: same[0]}
		}
	}
	if _, err := tx.UpsertPaper(p); err != nil {
		return err
	}
	return tx.Commit()
}
