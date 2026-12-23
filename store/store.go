// Package store holds the schema and every query kenrei runs. The whole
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

var ErrNotFound = errors.New("not found")

// querier is what *sql.DB and *sql.Tx share, so a query runs the same way in
// or out of a transaction.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Store is an open library, or (from Begin) one transaction on it.
type Store struct {
	db *sql.DB
	q  querier
	tx *sql.Tx
}

// Open opens (or creates) the library file at path and applies the Kenrei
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
// characters that would start a query or fragment escaped. Requests use the
// library at the same time, so a connection that finds it locked waits up to
// 5 seconds for it.
func dsn(path string) string {
	esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")
	return "file:" + esc.Replace(filepath.ToSlash(path)) + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
}

// OpenDB wraps an open SQLite connection and applies the Kenrei schema.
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

// Counts returns the number of papers, claims and links.
func (s *Store) Counts() (papers, claims, links int, err error) {
	err = s.q.QueryRowContext(bg,
		`SELECT (SELECT count(*) FROM papers), (SELECT count(*) FROM claims), (SELECT count(*) FROM links)`).
		Scan(&papers, &claims, &links)
	return
}
