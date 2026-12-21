package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// CountRun is one keyword count from the Count page. Summary and Papers
// hold the finished count as JSON; they are empty while the run is going.
type CountRun struct {
	ID int64
	CountSetup
	CountState
	Summary    string // totals and ratios
	Papers     string // filled by CountRunByID only
	CreatedAt  string
	FinishedAt string
}

// CountSetup is what a count was asked to do.
type CountSetup struct {
	Query        string
	Keywords     []string
	IncludeTitle bool
	Mode         string // abstract, fulltext, fulltext-only or methods-only
}

// CountState is how far a count has got.
type CountState struct {
	Status   string // running, done, failed or stopped
	Progress string // the latest progress line
	Error    string
}

const countCols = `id, query, keywords, include_title, mode, status, progress, error, summary, papers, created_at, finished_at`

// countListCols leaves out the per-paper JSON, which can be large.
const countListCols = `id, query, keywords, include_title, mode, status, progress, error, summary, '', created_at, finished_at`

func scanCountRun(sc interface{ Scan(...any) error }) (CountRun, error) {
	var c CountRun
	var kws string
	err := sc.Scan(&c.ID, &c.Query, &kws, &c.IncludeTitle, &c.Mode, &c.Status, &c.Progress, &c.Error, &c.Summary, &c.Papers, &c.CreatedAt, &c.FinishedAt)
	if err == nil {
		err = json.Unmarshal([]byte(kws), &c.Keywords)
	}
	return c, err
}

// CreateCountRun records a count that is starting.
func (s *Store) CreateCountRun(query string, keywords []string, includeTitle bool, mode string) (int64, error) {
	kws, err := json.Marshal(keywords)
	if err != nil {
		return 0, err
	}
	if mode == "" {
		mode = "abstract"
	}
	res, err := s.q.ExecContext(bg, `INSERT INTO count_runs (query, keywords, include_title, mode) VALUES (?, ?, ?, ?)`,
		query, string(kws), includeTitle, mode)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CountRunProgress sets a running count's latest progress line.
func (s *Store) CountRunProgress(id int64, line string) error {
	_, err := s.q.ExecContext(bg, `UPDATE count_runs SET progress = ? WHERE id = ? AND status = 'running'`, line, id)
	return err
}

// FinishCountRun records how a count ended.
func (s *Store) FinishCountRun(id int64, status, errText, summary, papers string) error {
	_, err := s.q.ExecContext(bg,
		`UPDATE count_runs SET status = ?, error = ?, summary = ?, papers = ?, finished_at = datetime('now') WHERE id = ?`,
		status, errText, summary, papers, id)
	return err
}

// StopRunningCounts marks counts left running by an earlier kenrei as
// stopped. Called at start-up, when no count can be running.
func (s *Store) StopRunningCounts() error {
	_, err := s.q.ExecContext(bg,
		`UPDATE count_runs SET status = 'stopped', error = 'kenrei was closed while this count ran', finished_at = datetime('now') WHERE status = 'running'`)
	return err
}

func (s *Store) CountRunByID(id int64) (CountRun, error) {
	c, err := scanCountRun(s.q.QueryRowContext(bg, `SELECT `+countCols+` FROM count_runs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// CountRuns lists counts, newest first, without their per-paper JSON.
func (s *Store) CountRuns() ([]CountRun, error) {
	rows, err := s.q.QueryContext(bg, `SELECT `+countListCols+` FROM count_runs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CountRun
	for rows.Next() {
		c, err := scanCountRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) DeleteCountRun(id int64) error {
	_, err := s.q.ExecContext(bg, `DELETE FROM count_runs WHERE id = ?`, id)
	return err
}
