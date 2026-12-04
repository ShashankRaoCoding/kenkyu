package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Flows are nagare pipelines kept in the library. A document links to a
// figure in a flow the way a symlink points at a file: by default it
// follows the flow as it is now, or it can be pinned to a frozen version.

// FlowGraph is the plain graph nagare runs.
type FlowGraph struct {
	Nodes []FlowNode `json:"nodes"`
	Links []FlowLink `json:"links"`
}

type FlowNode struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Params map[string]any `json:"params"`
}

type FlowLink struct {
	From  string `json:"from"`
	Out   int    `json:"out"`
	To    string `json:"to"`
	Input string `json:"input"`
}

// ParseFlowGraph reads a graph and puts it in a fixed order, so the same
// graph always gives the same JSON and the same hash.
func ParseFlowGraph(b []byte) (FlowGraph, error) {
	var g FlowGraph
	if len(strings.TrimSpace(string(b))) == 0 {
		return g, nil
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return g, fmt.Errorf("reading the flow's graph: %w", err)
	}
	g.canonical()
	return g, nil
}

func idLess(a, b string) bool {
	x, ex := strconv.Atoi(a)
	y, ey := strconv.Atoi(b)
	if ex == nil && ey == nil {
		return x < y
	}
	return a < b
}

func (g *FlowGraph) canonical() {
	if g.Nodes == nil {
		g.Nodes = []FlowNode{}
	}
	if g.Links == nil {
		g.Links = []FlowLink{}
	}
	for i := range g.Nodes {
		if g.Nodes[i].Params == nil {
			g.Nodes[i].Params = map[string]any{}
		}
	}
	sort.SliceStable(g.Nodes, func(i, j int) bool { return idLess(g.Nodes[i].ID, g.Nodes[j].ID) })
	sort.SliceStable(g.Links, func(i, j int) bool {
		a, b := g.Links[i], g.Links[j]
		if a.To != b.To {
			return idLess(a.To, b.To)
		}
		if a.Input != b.Input {
			return a.Input < b.Input
		}
		if a.From != b.From {
			return idLess(a.From, b.From)
		}
		return a.Out < b.Out
	})
}

// JSON is the graph in its fixed order. (Maps marshal with sorted keys.)
func (g FlowGraph) JSON() string {
	g.canonical()
	b, _ := json.Marshal(g)
	return string(b)
}

// Hash identifies the graph: its nodes, settings and links.
func (g FlowGraph) Hash() string {
	sum := sha256.Sum256([]byte(g.JSON()))
	return hex.EncodeToString(sum[:8])
}

// Node returns the node with this id.
func (g FlowGraph) Node(id string) (FlowNode, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return FlowNode{}, false
}

type Flow struct {
	ID        int64
	Name      string
	Graph     string // FlowGraph JSON
	Canvas    string // the node editor's JSON
	Hash      string
	CreatedAt string
	UpdatedAt string
	Versions  int // how many frozen versions (filled by Flows)
	Nodes     int // how many nodes (filled by Flows)
}

// NodeTitles reads node titles from the canvas JSON, by node id.
func (f Flow) NodeTitles() map[string]string {
	var c struct {
		Nodes []struct {
			ID    json.Number `json:"id"`
			Title string      `json:"title"`
		} `json:"nodes"`
	}
	out := map[string]string{}
	if json.Unmarshal([]byte(f.Canvas), &c) == nil {
		for _, n := range c.Nodes {
			out[n.ID.String()] = n.Title
		}
	}
	return out
}

type FlowVersion struct {
	FlowID    int64
	Version   int
	Graph     string
	Canvas    string
	Hash      string
	CreatedAt string
}

// FlowFigure is a figure drawn from a node of a flow (Version 0: the flow
// as it is now) or of one of its frozen versions.
type FlowFigure struct {
	FlowID    int64
	Version   int
	Node      string
	Hash      string
	NodeKey   string
	PNG       []byte
	CreatedAt string
}

var emptyGraph = FlowGraph{}.JSON()

func (s *Store) CreateFlow(name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Untitled flow"
	}
	res, err := s.q.ExecContext(bg, `INSERT INTO flows (name, graph, hash) VALUES (?, ?, ?)`,
		name, emptyGraph, FlowGraph{}.Hash())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const flowCols = `id, name, graph, canvas, hash, created_at, updated_at`

func scanFlow(sc interface{ Scan(...any) error }) (Flow, error) {
	var f Flow
	err := sc.Scan(&f.ID, &f.Name, &f.Graph, &f.Canvas, &f.Hash, &f.CreatedAt, &f.UpdatedAt)
	return f, err
}

func (s *Store) FlowByID(id int64) (Flow, error) {
	f, err := scanFlow(s.q.QueryRowContext(bg, `SELECT `+flowCols+` FROM flows WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// Flows lists flows, most recently edited first.
func (s *Store) Flows() ([]Flow, error) {
	rows, err := s.q.QueryContext(bg, `SELECT `+flowCols+`,
		(SELECT count(*) FROM flow_versions v WHERE v.flow_id = flows.id)
		FROM flows ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Flow
	for rows.Next() {
		var f Flow
		if err := rows.Scan(&f.ID, &f.Name, &f.Graph, &f.Canvas, &f.Hash, &f.CreatedAt, &f.UpdatedAt, &f.Versions); err != nil {
			return nil, err
		}
		if g, err := ParseFlowGraph([]byte(f.Graph)); err == nil {
			f.Nodes = len(g.Nodes)
		}
		f.Canvas = "" // not needed for a list
		out = append(out, f)
	}
	return out, rows.Err()
}

// SaveFlowGraph replaces a flow's graph and canvas and returns the graph's
// hash. Moving nodes around changes the canvas but not the hash.
func (s *Store) SaveFlowGraph(id int64, g FlowGraph, canvas string) (string, error) {
	hash := g.Hash()
	res, err := s.q.ExecContext(bg,
		`UPDATE flows SET graph = ?, canvas = ?, hash = ?, updated_at = datetime('now') WHERE id = ?`,
		g.JSON(), canvas, hash, id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return hash, nil
}

func (s *Store) RenameFlow(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Untitled flow"
	}
	res, err := s.q.ExecContext(bg, `UPDATE flows SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteFlow(id int64) error {
	_, err := s.q.ExecContext(bg, `DELETE FROM flows WHERE id = ?`, id)
	return err
}

// FreezeFlow makes a frozen version of the flow as it is now and returns its
// number. If the graph is already frozen, that version is returned instead.
func (s *Store) FreezeFlow(id int64) (int, error) {
	f, err := s.FlowByID(id)
	if err != nil {
		return 0, err
	}
	var v int
	err = s.q.QueryRowContext(bg, `SELECT version FROM flow_versions WHERE flow_id = ? AND hash = ?`, id, f.Hash).Scan(&v)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = s.q.QueryRowContext(bg, `SELECT coalesce(max(version), 0) + 1 FROM flow_versions WHERE flow_id = ?`, id).Scan(&v)
	if err != nil {
		return 0, err
	}
	_, err = s.q.ExecContext(bg,
		`INSERT INTO flow_versions (flow_id, version, graph, canvas, hash) VALUES (?, ?, ?, ?, ?)`,
		id, v, f.Graph, f.Canvas, f.Hash)
	return v, err
}

// LatestFlowVersion is the newest frozen version's number, 0 if none.
func (s *Store) LatestFlowVersion(id int64) (int, error) {
	var v int
	err := s.q.QueryRowContext(bg, `SELECT coalesce(max(version), 0) FROM flow_versions WHERE flow_id = ?`, id).Scan(&v)
	return v, err
}

func (s *Store) FlowVersion(id int64, version int) (FlowVersion, error) {
	var v FlowVersion
	err := s.q.QueryRowContext(bg,
		`SELECT flow_id, version, graph, canvas, hash, created_at FROM flow_versions WHERE flow_id = ? AND version = ?`,
		id, version).Scan(&v.FlowID, &v.Version, &v.Graph, &v.Canvas, &v.Hash, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// FlowFigure returns the stored figure for a node of a version (0: now).
func (s *Store) FlowFigure(id int64, version int, node string) (FlowFigure, error) {
	var f FlowFigure
	err := s.q.QueryRowContext(bg,
		`SELECT flow_id, version, node, hash, node_key, png, created_at FROM flow_figures
		 WHERE flow_id = ? AND version = ? AND node = ?`, id, version, node).
		Scan(&f.FlowID, &f.Version, &f.Node, &f.Hash, &f.NodeKey, &f.PNG, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// SaveFlowFigure stores (or replaces) a figure.
func (s *Store) SaveFlowFigure(f FlowFigure) error {
	_, err := s.q.ExecContext(bg,
		`INSERT INTO flow_figures (flow_id, version, node, hash, node_key, png) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (flow_id, version, node) DO UPDATE SET
		   hash = excluded.hash, node_key = excluded.node_key, png = excluded.png, created_at = datetime('now')`,
		f.FlowID, f.Version, f.Node, f.Hash, f.NodeKey, f.PNG)
	return err
}

// DocumentsUsingFlow lists the documents with a figure from this flow.
// Bodies are left out.
func (s *Store) DocumentsUsingFlow(id int64) ([]Document, error) {
	ref := fmt.Sprintf("](/fig/%d", id)
	rows, err := s.q.QueryContext(bg,
		`SELECT id, title, '', created_at, updated_at FROM documents
		 WHERE instr(body, ? || '/') > 0 OR instr(body, ? || '@') > 0
		 ORDER BY updated_at DESC, id DESC`, ref, ref)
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
