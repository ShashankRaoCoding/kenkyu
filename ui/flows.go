package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"

	"github.com/ShashankRaoCoding/kenrei/app/figures"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/flow"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// flowHandlers serves Flow: kenryu pipelines, and the figures documents and
// decks show from them.
type flowHandlers struct {
	*view
	figures *figures.Figures
	kenryu  *flow.Runtime // nil when Flow is off
}

func (h flowHandlers) routes(s *server.Server) {
	h.handle(s, "GET /flows", h.list)
	h.handle(s, "POST /flows", h.create)
	h.handle(s, "GET /flows/{id}", withID(h.page))
	h.handle(s, "GET /flows/{id}/graph", withID(h.graph))
	h.handle(s, "POST /flows/{id}/graph", withID(h.saveGraph))
	h.handle(s, "POST /flows/{id}/rename", withID(h.rename))
	h.handle(s, "POST /flows/{id}/delete", withID(h.delete))
	h.handle(s, "POST /flows/{id}/freeze", withID(h.freeze))
	h.handle(s, "GET /api/flows", h.json)
	h.handle(s, "GET /api/flows/{id}/nodes", withID(h.nodes))
	h.handle(s, "GET /fig/{ref}/{file}", h.figure)
	if h.kenryu != nil {
		s.Mux.Handle("/kenryu/", h.kenryu.Proxy("/kenryu"))
	} else {
		h.handle(s, "/kenryu/", func(http.ResponseWriter, *http.Request) error { return figures.ErrOff })
	}
}

func flowURL(id int64) string { return fmt.Sprintf("/flows/%d", id) }

// ---------- pages ----------

type flowsData struct {
	Flows   []store.Flow
	Nodes   string // the folder of node functions
	Address string // where kenryu listens
}

func (h flowHandlers) list(w http.ResponseWriter, r *http.Request) error {
	fs, err := h.st.Flows()
	if err != nil {
		return err
	}
	d := flowsData{Flows: fs}
	if h.kenryu != nil {
		d.Nodes, d.Address = h.kenryu.Folder(), h.kenryu.Address()
	}
	return h.render(w, r, "flows", "flows", "Flows", d)
}

type flowData struct {
	Flow store.Flow
	Docs []store.Document // that show its figures
}

func (h flowHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	f, err := h.st.FlowByID(id)
	if err != nil {
		return err
	}
	docs, err := h.st.DocumentsUsingFlow(id)
	if err != nil {
		return err
	}
	return h.render(w, r, "flow", "flow", f.Name, flowData{Flow: f, Docs: docs})
}

func (h flowHandlers) create(w http.ResponseWriter, r *http.Request) error {
	id, err := h.st.CreateFlow(r.FormValue("name"))
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		f, _ := h.st.FlowByID(id)
		return writeJSON(w, map[string]any{"id": id, "name": f.Name})
	}
	return redirect(w, r, flowURL(id))
}

func (h flowHandlers) rename(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.RenameFlow(id, r.FormValue("name")); err != nil {
		return err
	}
	if wantsJSON(r) {
		return noContent(w)
	}
	return redirect(w, r, flowURL(id))
}

func (h flowHandlers) delete(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.DeleteFlow(id); err != nil {
		return err
	}
	return redirectWith(w, r, "/flows", "Flow deleted. Figures from it now say so in their documents.")
}

// ---------- the canvas ----------

// graph is what kenryu's canvas loads when kenrei opens it.
func (h flowHandlers) graph(w http.ResponseWriter, r *http.Request, id int64) error {
	f, err := h.st.FlowByID(id)
	if err != nil {
		return err
	}
	var canvas json.RawMessage
	if json.Valid([]byte(f.Canvas)) {
		canvas = json.RawMessage(f.Canvas)
	}
	return writeJSON(w, map[string]any{"id": f.ID, "name": f.Name, "hash": f.Hash, "canvas": canvas})
}

// saveGraph is the canvas's autosave.
func (h flowHandlers) saveGraph(w http.ResponseWriter, r *http.Request, id int64) error {
	var req struct {
		Graph  json.RawMessage `json:"graph"`
		Canvas json.RawMessage `json:"canvas"`
	}
	if err := readJSON(r, 32<<20, &req); err != nil {
		return err
	}
	hash, err := figures.SaveGraph(h.st, id, req.Graph, req.Canvas)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"hash": hash})
}

// freeze pins the flow as it is now, and with node=7 that node's figure.
func (h flowHandlers) freeze(w http.ResponseWriter, r *http.Request, id int64) error {
	version, drawErr, err := h.figures.Freeze(r.Context(), id, r.FormValue("node"))
	if err != nil {
		return err
	}
	out := map[string]any{"version": version}
	if drawErr != nil {
		out["error"] = drawErr.Error()
	}
	return writeJSON(w, out)
}

// ---------- for the figure pickers ----------

type flowJSON struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Nodes   int    `json:"nodes"`
	Updated string `json:"updated"`
}

func (h flowHandlers) json(w http.ResponseWriter, r *http.Request) error {
	fs, err := h.st.Flows()
	if err != nil {
		return err
	}
	out := make([]flowJSON, 0, len(fs))
	for _, f := range fs {
		out = append(out, flowJSON{f.ID, f.Name, f.Nodes, f.UpdatedAt})
	}
	return writeJSON(w, out)
}

func (h flowHandlers) nodes(w http.ResponseWriter, r *http.Request, id int64) error {
	ns, err := figures.Nodes(h.st, id)
	if err != nil {
		return err
	}
	return writeJSON(w, ns)
}

// ---------- figures ----------

var (
	figRef  = regexp.MustCompile(`^(\d+)(?:@([0-9]*[1-9][0-9]*))?$`) // 3 or 3@2; there is no version 0
	figFile = regexp.MustCompile(`^(\w+)\.(png|json)$`)
)

// figureRef reads /fig/{ref}/{file}. kind is png for the picture, or json for
// what the editor shows under it.
func figureRef(r *http.Request) (ref figures.Ref, kind string, ok bool) {
	rm := figRef.FindStringSubmatch(r.PathValue("ref"))
	fm := figFile.FindStringSubmatch(r.PathValue("file"))
	if rm == nil || fm == nil {
		return ref, "", false
	}
	ref.Node = fm[1]
	ref.Flow, _ = strconv.ParseInt(rm[1], 10, 64)
	ref.Version, _ = strconv.Atoi(rm[2]) // 0, following the flow, when there is none
	return ref, fm[2], true
}

func (h flowHandlers) figure(w http.ResponseWriter, r *http.Request) error {
	ref, kind, ok := figureRef(r)
	if !ok {
		http.NotFound(w, r)
		return nil
	}
	if kind == "json" {
		return writeJSON(w, h.figures.Status(ref))
	}
	fig, stale, err := h.figures.Draw(r.Context(), ref)
	if err != nil && !stale {
		return figureProblem(err)
	}
	if ref.Version > 0 {
		w.Header().Set("Cache-Control", forever) // a pinned figure never changes
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if notModified(w, r, fmt.Sprintf(`"%s-%s-%d"`, fig.Hash, fig.NodeKey, len(fig.PNG))) {
		return nil
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(fig.PNG)
	return nil
}

// figureProblem says what kind of problem a failed drawing is.
func figureProblem(err error) error {
	switch {
	case problem.KindOf(err) != 0:
		return err
	case errors.Is(err, store.ErrNotFound):
		return problem.From(problem.NotFound, err)
	}
	return problem.From(problem.Undrawable, err)
}
