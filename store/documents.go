package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Document is a draft written on the Write page: Markdown, with citations
// written the Pandoc way, [@Smith2020] or [@Smith2020; @Doe2019].
type Document struct {
	ID        int64
	Title     string
	Body      string
	CreatedAt string
	UpdatedAt string
}

const docCols = `id, title, body, created_at, updated_at`

func scanDocument(sc interface{ Scan(...any) error }) (Document, error) {
	var d Document
	err := sc.Scan(&d.ID, &d.Title, &d.Body, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

// CreateDocument starts an empty document and returns its id.
func (s *Store) CreateDocument(title string) (int64, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Untitled"
	}
	res, err := s.q.ExecContext(bg, `INSERT INTO documents (title) VALUES (?)`, title)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SaveDocument replaces a document's title and body.
func (s *Store) SaveDocument(d Document) error {
	title := strings.TrimSpace(d.Title)
	if title == "" {
		title = "Untitled"
	}
	res, err := s.q.ExecContext(bg,
		`UPDATE documents SET title = ?, body = ?, updated_at = datetime('now') WHERE id = ?`,
		title, d.Body, d.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DocumentByID(id int64) (Document, error) {
	d, err := scanDocument(s.q.QueryRowContext(bg, `SELECT `+docCols+` FROM documents WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// Documents lists documents, most recently edited first. Bodies are left
// out; open one with DocumentByID.
func (s *Store) Documents() ([]Document, error) {
	rows, err := s.q.QueryContext(bg,
		`SELECT id, title, '', created_at, updated_at FROM documents ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) DeleteDocument(id int64) error {
	_, err := s.q.ExecContext(bg, `DELETE FROM documents WHERE id = ?`, id)
	return err
}
