// Package store holds the schema and every query kenkyu runs. The whole
// library is a single SQLite file.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

//go:embed schema.sql
var schema string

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

var ErrNotFound = errors.New("not found")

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

// Hit is one search result: a claim, its BM25 score and the papers behind it.
type Hit struct {
	Claim     Claim
	Score     float64 // higher is better
	Highlight string  // claim text with matched terms wrapped in \x02 ... \x03
	Links     []Link
}

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type Store struct {
	db *sql.DB
	q  querier
	tx *sql.Tx
}

// Open opens (or creates) the library file at path and applies the Kensen
// schema. kumo's Database is not used for this: it opens a fixed kumo.db,
// panics on failure and only offers Query with no arguments, no Exec and
// no transactions, so the store opens its own connection. The DSN is the
// one kumo uses (modernc driver, foreign keys on).
func Open(path string) (*Store, error) {
	db, err := sql.Open(driverName, dsn(path))
	if err != nil {
		return nil, err
	}
	st, err := OpenDB(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return st, nil
}

// dsn turns a file path into the file: URI the driver expects, with the
// characters that would start a query or fragment escaped.
func dsn(path string) string {
	esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")
	return "file:" + esc.Replace(filepath.ToSlash(path)) + "?_pragma=foreign_keys(1)"
}

// OpenDB wraps an open SQLite connection and applies the Kensen schema.
func OpenDB(db *sql.DB) (*Store, error) {
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("applying schema (is FTS5 available?): %w", err)
	}
	return &Store{db: db, q: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Begin returns a Store whose queries run inside one transaction.
func (s *Store) Begin() (*Store, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	return &Store{db: s.db, q: tx, tx: tx}, nil
}

func (s *Store) Commit() error   { return s.tx.Commit() }
func (s *Store) Rollback() error { return s.tx.Rollback() }

var bg = context.Background()

// ---------- papers ----------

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

// ---------- claims ----------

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

// Counts returns the number of papers, claims and links.
func (s *Store) Counts() (papers, claims, links int, err error) {
	err = s.q.QueryRowContext(bg,
		`SELECT (SELECT count(*) FROM papers), (SELECT count(*) FROM claims), (SELECT count(*) FROM links)`).
		Scan(&papers, &claims, &links)
	return
}

// ---------- links ----------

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

// ---------- search ----------

// Search runs an FTS5 MATCH query (see package search for how a draft
// sentence becomes one) and returns claims ranked by BM25, best first.
// Column weights: text 1.0, tags 2.0, note 0.5.
func (s *Store) Search(match string, limit int) ([]Hit, error) {
	if strings.TrimSpace(match) == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(bg, `
		SELECT `+claimCols+`,
		       bm25(claims_fts, 1.0, 2.0, 0.5) AS score,
		       highlight(claims_fts, 0, char(2), char(3))
		FROM claims_fts JOIN claims c ON c.id = claims_fts.rowid
		WHERE claims_fts MATCH ?
		ORDER BY score, c.id
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, err
	}
	var hits []Hit
	var ids []int64
	for rows.Next() {
		var h Hit
		c, err := scanClaim(rows, &h.Score, &h.Highlight)
		if err != nil {
			rows.Close()
			return nil, err
		}
		h.Claim = c
		h.Score = -h.Score // bm25() is negative; flip so higher is better
		hits = append(hits, h)
		ids = append(ids, c.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	links, err := s.LinksForClaims(ids...)
	if err != nil {
		return nil, err
	}
	for i := range hits {
		hits[i].Links = links[hits[i].Claim.ID]
	}
	return hits, nil
}
