package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Claim is one thing the library lets you say. PaperCount is filled by
// Claims only.
type Claim struct {
	ID         int64
	Text       string
	Tags       string
	Note       string
	CreatedAt  string
	UpdatedAt  string
	PaperCount int
}

// TagList splits the comma-separated tags.
func (c Claim) TagList() []string { return SplitTags(c.Tags) }

const claimCols = `c.id, c.text, c.tags, c.note, c.created_at, c.updated_at`

func scanClaim(sc interface{ Scan(...any) error }, extra ...any) (Claim, error) {
	var c Claim
	dest := append([]any{&c.ID, &c.Text, &c.Tags, &c.Note, &c.CreatedAt, &c.UpdatedAt}, extra...)
	err := sc.Scan(dest...)
	return c, err
}

// SplitTags turns "grn, Benchmarking ,," into ["grn", "benchmarking"].
func SplitTags(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.Split(s, ",") {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// NormaliseTags returns tags in canonical "a, b, c" form.
func NormaliseTags(s string) string { return strings.Join(SplitTags(s), ", ") }

func (s *Store) CreateClaim(c Claim) (int64, error) {
	text := strings.TrimSpace(c.Text)
	if text == "" {
		return 0, errors.New("claim text is empty")
	}
	res, err := s.q.ExecContext(bg, `INSERT INTO claims (text, tags, note) VALUES (?, ?, ?)`,
		text, NormaliseTags(c.Tags), strings.TrimSpace(c.Note))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateClaim(c Claim) error {
	text := strings.TrimSpace(c.Text)
	if text == "" {
		return errors.New("claim text is empty")
	}
	res, err := s.q.ExecContext(bg,
		`UPDATE claims SET text = ?, tags = ?, note = ?, updated_at = datetime('now') WHERE id = ?`,
		text, NormaliseTags(c.Tags), strings.TrimSpace(c.Note), c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteClaim(id int64) error {
	_, err := s.q.ExecContext(bg, `DELETE FROM claims WHERE id = ?`, id)
	return err
}

func (s *Store) ClaimByID(id int64) (Claim, error) {
	c, err := scanClaim(s.q.QueryRowContext(bg, `SELECT `+claimCols+` FROM claims c WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// ClaimByText finds a claim with exactly this text (after trimming).
func (s *Store) ClaimByText(text string) (Claim, error) {
	c, err := scanClaim(s.q.QueryRowContext(bg,
		`SELECT `+claimCols+` FROM claims c WHERE c.text = ? ORDER BY c.id LIMIT 1`, strings.TrimSpace(text)))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// Claims lists claims, most recently changed first, optionally only those
// carrying tag. limit <= 0 means no limit.
func (s *Store) Claims(tag string, limit int) ([]Claim, error) {
	q := `SELECT ` + claimCols + `, (SELECT count(*) FROM links l WHERE l.claim_id = c.id) FROM claims c`
	var args []any
	if t := strings.ToLower(strings.TrimSpace(tag)); t != "" {
		// tags are stored normalised as "a, b, c"
		q += ` WHERE (', ' || c.tags || ',') LIKE ?`
		args = append(args, "%, "+t+",%")
	}
	q += ` ORDER BY c.updated_at DESC, c.id DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := s.q.QueryContext(bg, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Claim
	for rows.Next() {
		var n int
		c, err := scanClaim(rows, &n)
		if err != nil {
			return nil, err
		}
		c.PaperCount = n
		out = append(out, c)
	}
	return out, rows.Err()
}
