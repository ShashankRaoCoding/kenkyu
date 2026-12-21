package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Paper is one publication. ClaimCount is filled by Papers only.
type Paper struct {
	ID         int64
	Citekey    string
	DOI        string
	Title      string
	Authors    string
	Year       string
	Venue      string
	ClaimCount int
}

const paperCols = `p.id, p.citekey, p.doi, p.title, p.authors, p.year, p.venue`

func scanPaper(sc interface{ Scan(...any) error }, extra ...any) (Paper, error) {
	var p Paper
	dest := append([]any{&p.ID, &p.Citekey, &p.DOI, &p.Title, &p.Authors, &p.Year, &p.Venue}, extra...)
	err := sc.Scan(dest...)
	return p, err
}

// UpsertPaper inserts a paper or updates the metadata of the paper with the
// same citekey. It reports whether a new row was created.
func (s *Store) UpsertPaper(p Paper) (created bool, err error) {
	if strings.TrimSpace(p.Citekey) == "" {
		return false, errors.New("paper has no citekey")
	}
	var id int64
	err = s.q.QueryRowContext(bg, `SELECT id FROM papers WHERE citekey = ?`, p.Citekey).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = s.q.ExecContext(bg,
			`INSERT INTO papers (citekey, doi, title, authors, year, venue) VALUES (?, ?, ?, ?, ?, ?)`,
			p.Citekey, p.DOI, p.Title, p.Authors, p.Year, p.Venue)
		return err == nil, err
	case err != nil:
		return false, err
	}
	_, err = s.q.ExecContext(bg,
		`UPDATE papers SET doi = ?, title = ?, authors = ?, year = ?, venue = ? WHERE id = ?`,
		p.DOI, p.Title, p.Authors, p.Year, p.Venue, id)
	return false, err
}

func (s *Store) PaperByID(id int64) (Paper, error) {
	p, err := scanPaper(s.q.QueryRowContext(bg, `SELECT `+paperCols+` FROM papers p WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *Store) PaperByCitekey(key string) (Paper, error) {
	p, err := scanPaper(s.q.QueryRowContext(bg, `SELECT `+paperCols+` FROM papers p WHERE p.citekey = ?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// PapersByDOI returns papers with this (normalised) DOI.
func (s *Store) PapersByDOI(doi string) ([]Paper, error) {
	rows, err := s.q.QueryContext(bg, `SELECT `+paperCols+` FROM papers p WHERE p.doi = ? AND p.doi <> ''`, doi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Paper
	for rows.Next() {
		p, err := scanPaper(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Papers lists papers, newest first by year, optionally filtered by a
// substring of citekey, title, authors, DOI or venue. limit <= 0 means no limit.
func (s *Store) Papers(filter string, limit int) ([]Paper, error) {
	q := `SELECT ` + paperCols + `, (SELECT count(*) FROM links l WHERE l.paper_id = p.id)
	      FROM papers p`
	var args []any
	if f := strings.TrimSpace(filter); f != "" {
		q += ` WHERE p.citekey LIKE ? OR p.title LIKE ? OR p.authors LIKE ? OR p.doi LIKE ? OR p.venue LIKE ?`
		like := "%" + f + "%"
		args = append(args, like, like, like, like, like)
	}
	q += ` ORDER BY p.year DESC, p.citekey`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := s.q.QueryContext(bg, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Paper
	for rows.Next() {
		var n int
		p, err := scanPaper(rows, &n)
		if err != nil {
			return nil, err
		}
		p.ClaimCount = n
		out = append(out, p)
	}
	return out, rows.Err()
}
