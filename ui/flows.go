package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ShashankRaoCoding/kenrei/flow"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Flow: kenryu pipelines inside kenrei. A flow is a graph of Python
// functions kept in the library; a document shows a figure from one of its
// nodes the way a symlink points at a file:
//
//	![Volcano plot](/fig/3/7.png)     follows flow 3 as it is now
//	![Volcano plot](/fig/3@2/7.png)   pinned to flow 3's frozen version 2
//
// A figure that follows the flow is redrawn when the flow, or the code of a
// function it uses, changes. A pinned figure is drawn once and kept; its
// caption warns when the flow has changed since.

// FigureDPI is the resolution figures are drawn at for documents.
const FigureDPI = 200

// UseFlow turns on Flow, with kenryu run by rt.
func (u *UI) UseFlow(rt *flow.Runtime) { u.flow = rt }

// figErrors remembers why a figure could not be drawn, for its caption.
type figErrors struct {
	mu sync.Mutex
	m  map[string]string
}

func (f *figErrors) set(key string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]string{}
	}
	if err == nil {
		delete(f.m, key)
	} else {
		f.m[key] = err.Error()
	}
}

func (f *figErrors) get(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m[key]
}

func figKey(flow int64, version int, node string) string {
	return fmt.Sprintf("%d@%d/%s", flow, version, node)
}

var errFlowOff = errors.New("Flow is not available in this kenrei")

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// ---------- pages ----------

type flowsData struct {
	Flows   []store.Flow
	Nodes   string // the folder of node functions
	Address string // where kenryu listens
}

func (u *UI) flowsPage(w http.ResponseWriter, r *http.Request) {
	fs, err := u.st.Flows()
	if err != nil {
		u.fail(w, err)
		return
	}
	d := flowsData{Flows: fs}
	if u.flow != nil {
		d.Nodes = u.flow.Folder()
		d.Address = u.flow.Address()
	}
	u.render(w, r, "flows", "flows", "Flows", d)
}

type flowData struct {
	Flow store.Flow
	Docs []store.Document
}

func (u *UI) flowPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	f, err := u.st.FlowByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	docs, err := u.st.DocumentsUsingFlow(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, r, "flow", "flow", f.Name, flowData{Flow: f, Docs: docs})
}

func (u *UI) createFlow(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("name")
	id, err := u.st.CreateFlow(name)
	if err != nil {
		u.fail(w, err)
		return
	}
	if wantsJSON(r) {
		f, _ := u.st.FlowByID(id)
		writeJSON(w, map[string]any{"id": id, "name": f.Name})
		return
	}
	redirect(w, r, fmt.Sprintf("/flows/%d", id))
}

func (u *UI) renameFlow(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.RenameFlow(id, r.FormValue("name")); err != nil {
		u.fail(w, err)
		return
	}
	if wantsJSON(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	redirect(w, r, fmt.Sprintf("/flows/%d", id))
}

func (u *UI) deleteFlow(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.DeleteFlow(id); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash("/flows", "Flow deleted. Figures from it now say so in their documents."))
}

// ---------- the canvas's graph ----------

// flowGraph is what kenryu's canvas loads when kenrei opens it.
func (u *UI) flowGraph(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	f, err := u.st.FlowByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	var canvas json.RawMessage
	if json.Valid([]byte(f.Canvas)) {
		canvas = json.RawMessage(f.Canvas)
	}
	writeJSON(w, map[string]any{"id": f.ID, "name": f.Name, "hash": f.Hash, "canvas": canvas})
}

// saveFlowGraph is the canvas's autosave.
func (u *UI) saveFlowGraph(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	var req struct {
		Graph  json.RawMessage `json:"graph"`
		Canvas json.RawMessage `json:"canvas"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	g, err := store.ParseFlowGraph(req.Graph)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	canvas := ""
	if len(req.Canvas) > 0 && json.Valid(req.Canvas) {
		canvas = string(req.Canvas)
	}
	hash, err := u.st.SaveFlowGraph(id, g, canvas)
	if err != nil {
		u.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"hash": hash})
}

// freezeFlow pins: it freezes the flow as it is now (or finds the frozen
// version that matches it) and, given ?node=, draws that node's figure for
// the version so it is kept from now on.
func (u *UI) freezeFlow(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	v, err := u.st.FreezeFlow(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	out := map[string]any{"version": v}
	if node := r.FormValue("node"); node != "" && u.flow != nil {
		if _, _, err := u.drawFigure(r.Context(), id, v, node); err != nil {
			out["error"] = err.Error()
		}
	}
	writeJSON(w, out)
}

// flowsJSON lists flows for the Write page's figure picker.
func (u *UI) flowsJSON(w http.ResponseWriter, r *http.Request) {
	fs, err := u.st.Flows()
	if err != nil {
		u.fail(w, err)
		return
	}
	type item struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Nodes   int    `json:"nodes"`
		Updated string `json:"updated"`
	}
	out := make([]item, 0, len(fs))
	for _, f := range fs {
		out = append(out, item{f.ID, f.Name, f.Nodes, f.UpdatedAt})
	}
	writeJSON(w, out)
}

// flowNodesJSON lists a flow's nodes for the deck editor's figure picker:
// [{"id": "7", "title": "Volcano plot", "type": "plots.volcano"}].
func (u *UI) flowNodesJSON(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	f, err := u.st.FlowByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	g, err := store.ParseFlowGraph([]byte(f.Graph))
	if err != nil {
		u.fail(w, err)
		return
	}
	type item struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Type  string `json:"type"`
	}
	out := make([]item, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, item{n.ID, nodeTitle(f, n), n.Type})
	}
	writeJSON(w, out)
}

// ---------- figures ----------

var (
	figRef  = regexp.MustCompile(`^(\d+)(?:@(\d+))?$`)
	figFile = regexp.MustCompile(`^(\w+)\.(png|json)$`)
)

// figure serves /fig/{ref}/{file}: the picture (7.png) or what the editor
// shows under it (7.json).
func (u *UI) figure(w http.ResponseWriter, r *http.Request) {
	rm := figRef.FindStringSubmatch(r.PathValue("ref"))
	fm := figFile.FindStringSubmatch(r.PathValue("file"))
	if rm == nil || fm == nil {
		http.NotFound(w, r)
		return
	}
	id, _ := strconv.ParseInt(rm[1], 10, 64)
	version := 0
	if rm[2] != "" {
		version, _ = strconv.Atoi(rm[2])
		if version == 0 {
			http.NotFound(w, r)
			return
		}
	}
	node := fm[1]
	if fm[2] == "json" {
		writeJSON(w, u.figureStatus(id, version, node))
		return
	}
	if u.flow == nil {
		http.Error(w, errFlowOff.Error(), http.StatusServiceUnavailable)
		return
	}
	fig, stale, err := u.drawFigure(r.Context(), id, version, node)
	if err != nil && !stale {
		code := http.StatusUnprocessableEntity
		if errors.Is(err, store.ErrNotFound) {
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
		return
	}
	etag := fmt.Sprintf(`"%s-%s-%d"`, fig.Hash, fig.NodeKey, len(fig.PNG))
	w.Header().Set("ETag", etag)
	// Pinned figures never change; ones that follow the flow are checked each time.
	if version > 0 {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(fig.PNG)
}

// drawFigure returns a node's figure, drawing it if needed. stale is true
// when drawing failed but an older figure was there to return instead.
func (u *UI) drawFigure(ctx context.Context, id int64, version int, node string) (fig store.FlowFigure, stale bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	key := figKey(id, version, node)
	defer func() { u.figErrs.set(key, err) }()

	if version > 0 {
		if fig, err := u.st.FlowFigure(id, version, node); err == nil {
			return fig, false, nil
		}
		ver, err := u.st.FlowVersion(id, version)
		if err != nil {
			return fig, false, err
		}
		g, err := store.ParseFlowGraph([]byte(ver.Graph))
		if err != nil {
			return fig, false, err
		}
		if _, ok := g.Node(node); !ok {
			return fig, false, fmt.Errorf("version %d of the flow has no node %s: %w", version, node, store.ErrNotFound)
		}
		// The flow as it is now may be this very version, already drawn.
		if now, err := u.st.FlowFigure(id, 0, node); err == nil && now.Hash == ver.Hash {
			fig = store.FlowFigure{FlowID: id, Version: version, Node: node, Hash: ver.Hash, NodeKey: now.NodeKey, PNG: now.PNG}
		} else {
			png, nk, err := u.flow.Figure(ctx, ver.Graph, node, FigureDPI)
			if err != nil {
				return fig, false, err
			}
			fig = store.FlowFigure{FlowID: id, Version: version, Node: node, Hash: ver.Hash, NodeKey: nk, PNG: png}
		}
		return fig, false, u.st.SaveFlowFigure(fig)
	}

	f, err := u.st.FlowByID(id)
	if err != nil {
		return fig, false, err
	}
	g, err := store.ParseFlowGraph([]byte(f.Graph))
	if err != nil {
		return fig, false, err
	}
	if _, ok := g.Node(node); !ok {
		return fig, false, fmt.Errorf("the flow has no node %s: %w", node, store.ErrNotFound)
	}
	graph := g.JSON()
	stored, serr := u.st.FlowFigure(id, 0, node)
	if serr == nil && stored.Hash == f.Hash {
		// Same graph. If kenryu is running anyway, ask (from its cache)
		// whether the functions behind the node changed; if it is not,
		// don't start Python just to show a figure.
		nk, ok := u.flow.Key(ctx, graph, node)
		if !ok || nk == stored.NodeKey {
			return stored, false, nil
		}
	}
	png, nk, err := u.flow.Figure(ctx, graph, node, FigureDPI)
	if err != nil {
		if serr == nil {
			return stored, true, err
		}
		return fig, false, err
	}
	fig = store.FlowFigure{FlowID: id, Version: 0, Node: node, Hash: f.Hash, NodeKey: nk, PNG: png}
	return fig, false, u.st.SaveFlowFigure(fig)
}

// figStatus is what the editor shows with a figure.
type figStatus struct {
	Flow    int64  `json:"flow"`
	Name    string `json:"name,omitempty"`
	Node    string `json:"node"`
	Title   string `json:"title,omitempty"`
	Version int    `json:"version"` // 0: follows the flow
	Latest  int    `json:"latest"`  // the newest frozen version, 0 if none
	// Missing says what no longer exists: "flow", "version" or "node".
	Missing string `json:"missing,omitempty"`
	// Changed: pinned, and the flow has been edited since that version.
	Changed bool `json:"changed"`
	// Stale: follows the flow, and the figure shown was drawn from an
	// earlier graph because redrawing failed.
	Stale   bool   `json:"stale"`
	Drawn   string `json:"drawn,omitempty"`
	Error   string `json:"error,omitempty"`
	Running bool   `json:"running"` // kenryu is running
}

func (u *UI) figureStatus(id int64, version int, node string) figStatus {
	s := figStatus{Flow: id, Node: node, Version: version, Error: u.figErrs.get(figKey(id, version, node))}
	if u.flow != nil {
		s.Running = u.flow.Running()
	} else {
		s.Error = errFlowOff.Error()
	}
	f, err := u.st.FlowByID(id)
	if err != nil {
		s.Missing = "flow"
		return s
	}
	s.Name = f.Name
	s.Latest, _ = u.st.LatestFlowVersion(id)
	graph, hash := f.Graph, f.Hash
	if version > 0 {
		ver, err := u.st.FlowVersion(id, version)
		if err != nil {
			s.Missing = "version"
			return s
		}
		graph, hash = ver.Graph, ver.Hash
		s.Changed = ver.Hash != f.Hash
		f.Canvas = ver.Canvas
	}
	g, err := store.ParseFlowGraph([]byte(graph))
	n, ok := g.Node(node)
	if err != nil || !ok {
		s.Missing = "node"
		return s
	}
	s.Title = nodeTitle(f, n)
	if fig, err := u.st.FlowFigure(id, version, node); err == nil {
		s.Drawn = fig.CreatedAt
		s.Stale = version == 0 && fig.Hash != hash
	}
	return s
}

// nodeTitle is the node's title on the canvas, or, when it has the default
// title (which the canvas doesn't store), the one kenryu gives its function:
// rnaseq.volcano_plot is "Volcano plot".
func nodeTitle(f store.Flow, n store.FlowNode) string {
	if t := f.NodeTitles()[n.ID]; t != "" {
		return t
	}
	name := n.Type[strings.LastIndex(n.Type, ".")+1:]
	name = strings.ReplaceAll(name, "_", " ")
	if name == "" {
		return "node " + n.ID
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
