package ui

import (
	"bytes"
	"fmt"
	"io"
	"net/http"

	"github.com/ShashankRaoCoding/kenrei/app/counts"
	"github.com/ShashankRaoCoding/kenrei/app/papers"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// countHandlers serves the Count page: kenrei count in the browser.
type countHandlers struct {
	*view
	runner *counts.Runner
	res    *lookup.Resolver
}

func (h countHandlers) routes(s *server.Server) {
	h.handle(s, "GET /count", h.list)
	h.handle(s, "POST /count", h.start)
	h.handle(s, "GET /count/{id}", withID(h.page))
	h.handle(s, "GET /count/{id}/status", withID(h.status))
	h.handle(s, "POST /count/{id}/stop", withID(h.stop))
	h.handle(s, "POST /count/{id}/delete", withID(h.delete))
	h.handle(s, "POST /count/{id}/add", withID(h.addPaper))
	h.handle(s, "GET /count/{id}/summary.csv", withID(h.csv("summary", counts.WriteSummaryCSV)))
	h.handle(s, "GET /count/{id}/papers.csv", withID(h.csv("papers", counts.WritePapersCSV)))
}

func countURL(id int64) string { return fmt.Sprintf("/count/%d", id) }

// ---------- the list and the form ----------

type countsData struct {
	countForm
	Runs []countRun
}

// countForm is the "Count keywords" form as typed so far.
type countForm struct {
	Query        string
	Keywords     string // one per line
	IncludeTitle bool
	Mode         string
	Err          string
}

// countRun is a run with its totals read. Its Summary hides the run's own,
// which is JSON.
type countRun struct {
	store.CountRun
	Summary *counts.Summary
}

func (h countHandlers) list(w http.ResponseWriter, r *http.Request) error {
	return h.renderList(w, r, countForm{Mode: counts.DefaultMode})
}

func (h countHandlers) renderList(w http.ResponseWriter, r *http.Request, f countForm) error {
	runs, err := h.st.CountRuns()
	if err != nil {
		return err
	}
	d := countsData{countForm: f}
	for _, run := range runs {
		d.Runs = append(d.Runs, countRun{CountRun: run, Summary: counts.ParseSummary(run)})
	}
	return h.render(w, r, "count", "count", "Count", d)
}

func (h countHandlers) start(w http.ResponseWriter, r *http.Request) error {
	f := countForm{
		Query:        trimmed(r, "query"),
		Keywords:     r.FormValue("keywords"),
		IncludeTitle: r.FormValue("include_title") != "",
		Mode:         r.FormValue("mode"),
	}
	id, err := h.runner.Start(f.Query, f.Keywords, f.IncludeTitle, f.Mode)
	if problem.KindOf(err) == problem.Invalid {
		f.Err = err.Error()
		if !counts.ValidMode(f.Mode) {
			f.Mode = counts.DefaultMode
		}
		return h.renderList(w, r, f)
	}
	if err != nil {
		return err
	}
	return redirect(w, r, countURL(id))
}

// ---------- one run ----------

type countData struct {
	Run     store.CountRun
	Summary *counts.Summary
	counts.Selection
}

func (h countHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	run, err := h.st.CountRunByID(id)
	if err != nil {
		return err
	}
	sel, err := counts.Select(h.st, run, r.URL.Query().Get("show"))
	if err != nil {
		return err
	}
	return h.render(w, r, "count_run", "count", fmt.Sprintf("Count #%d", id), countData{Run: run, Summary: counts.ParseSummary(run), Selection: sel})
}

// status is polled while a count runs. When it has finished, the page
// reloads to show the result.
func (h countHandlers) status(w http.ResponseWriter, r *http.Request, id int64) error {
	run, err := h.st.CountRunByID(id)
	if err != nil {
		return err
	}
	if run.Status != "running" {
		w.Header().Set("HX-Refresh", "true")
		return noContent(w)
	}
	return h.exec(w, "count_run", "count_status", countData{Run: run})
}

func (h countHandlers) stop(w http.ResponseWriter, r *http.Request, id int64) error {
	h.runner.Stop(id)
	return redirect(w, r, countURL(id))
}

func (h countHandlers) delete(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.runner.Delete(id); err != nil {
		return err
	}
	return redirectWith(w, r, "/count", "Deleted count #%d.", id)
}

// csv downloads part of a finished count.
func (h countHandlers) csv(part string, write func(io.Writer, store.CountRun) error) func(http.ResponseWriter, *http.Request, int64) error {
	return func(w http.ResponseWriter, r *http.Request, id int64) error {
		run, err := h.st.CountRunByID(id)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := write(&buf, run); err != nil {
			return err
		}
		return download(w, "text/csv; charset=utf-8", fmt.Sprintf("count-%d-%s.csv", id, part), buf.Bytes())
	}
}

type countAdded struct {
	Paper store.Paper
	Added bool
	Err   string
}

// addPaper adds one of a count's papers to the library by PMID.
func (h countHandlers) addPaper(w http.ResponseWriter, r *http.Request, _ int64) error {
	var d countAdded
	p, added, err := papers.ByPMID(r.Context(), h.st, h.res, trimmed(r, "pmid"))
	if err != nil {
		d.Err = err.Error()
	} else {
		d.Paper, d.Added = p, added
	}
	return h.exec(w, "count_run", "count_added", d)
}
