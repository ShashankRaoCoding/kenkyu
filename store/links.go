package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// LinkTypes are the ways a paper can bear on a claim, in display order.
var LinkTypes = []string{"supports", "partially supports", "contradicts"}

// ValidLinkType reports whether t is one of LinkTypes.
func ValidLinkType(t string) bool {
	for _, lt := range LinkTypes {
		if t == lt {
			return true
		}
	}
	return false
}

// Link says how one paper bears on one claim.
type Link struct {
	ID      int64
	ClaimID int64
	PaperID int64
	Type    string
	Page    string
	Quote   string
	Paper   Paper // filled when listing links for a claim
	Claim   Claim // filled when listing links for a paper
}

// AddLink links a paper to a claim. If the pair is already linked, its type,
// page and quote are replaced.
func (s *Store) AddLink(l Link) error {
	if !ValidLinkType(l.Type) {
		return fmt.Errorf("unknown link type %q", l.Type)
	}
	_, err := s.q.ExecContext(bg, `
		INSERT INTO links (claim_id, paper_id, type, page, quote) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (claim_id, paper_id) DO UPDATE SET type = excluded.type, page = excluded.page, quote = excluded.quote`,
		l.ClaimID, l.PaperID, l.Type, strings.TrimSpace(l.Page), strings.TrimSpace(l.Quote))
	if err == nil {
		_, err = s.q.ExecContext(bg, `UPDATE claims SET updated_at = datetime('now') WHERE id = ?`, l.ClaimID)
	}
	return err
}

func (s *Store) DeleteLink(id int64) error {
	_, err := s.q.ExecContext(bg, `DELETE FROM links WHERE id = ?`, id)
	return err
}

func (s *Store) LinkByID(id int64) (Link, error) {
	var l Link
	err := s.q.QueryRowContext(bg, `SELECT id, claim_id, paper_id, type, page, quote FROM links WHERE id = ?`, id).
		Scan(&l.ID, &l.ClaimID, &l.PaperID, &l.Type, &l.Page, &l.Quote)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

const linkOrder = `CASE l.type WHEN 'supports' THEN 0 WHEN 'partially supports' THEN 1 ELSE 2 END`

// LinksForClaims returns, for each claim id, its links with Paper filled in.
func (s *Store) LinksForClaims(ids ...int64) (map[int64][]Link, error) {
	out := map[int64][]Link{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.q.QueryContext(bg, `
		SELECT l.id, l.claim_id, l.paper_id, l.type, l.page, l.quote, `+paperCols+`
		FROM links l JOIN papers p ON p.id = l.paper_id
		WHERE l.claim_id IN (`+ph+`)
		ORDER BY `+linkOrder+`, p.year, p.citekey`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Link
		p := &l.Paper
		if err := rows.Scan(&l.ID, &l.ClaimID, &l.PaperID, &l.Type, &l.Page, &l.Quote,
			&p.ID, &p.Citekey, &p.DOI, &p.Title, &p.Authors, &p.Year, &p.Venue); err != nil {
			return nil, err
		}
		out[l.ClaimID] = append(out[l.ClaimID], l)
	}
	return out, rows.Err()
}

// LinksForPaper returns every claim a paper bears on, with Claim filled in.
func (s *Store) LinksForPaper(paperID int64) ([]Link, error) {
	rows, err := s.q.QueryContext(bg, `
		SELECT l.id, l.claim_id, l.paper_id, l.type, l.page, l.quote, `+claimCols+`
		FROM links l JOIN claims c ON c.id = l.claim_id
		WHERE l.paper_id = ?
		ORDER BY `+linkOrder+`, c.updated_at DESC`, paperID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Link
	for rows.Next() {
		var l Link
		c := &l.Claim
		if err := rows.Scan(&l.ID, &l.ClaimID, &l.PaperID, &l.Type, &l.Page, &l.Quote,
			&c.ID, &c.Text, &c.Tags, &c.Note, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
