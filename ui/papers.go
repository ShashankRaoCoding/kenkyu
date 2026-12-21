package ui

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/papers"
	"github.com/ShashankRaoCoding/kenrei/bib"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// paperHandlers serves the papers, and the ways to add them: from a link,
// from the "+ kenrei" bookmark, and from a .bib file.
type paperHandlers struct {
	*view
	res *lookup.Resolver
}

func (h paperHandlers) routes(s *server.Server) {
	h.handle(s, "GET /papers", h.list)
	h.handle(s, "GET /papers/new", h.form)
	h.handle(s, "POST /papers/lookup", h.lookup)
	h.handle(s, "POST /papers", h.create)
	h.handle(s, "GET /papers/{id}", withID(h.page))
	h.handle(s, "GET /api/papers", h.json)
	h.handle(s, "GET /import", h.importForm)
	h.handle(s, "POST /import", h.importBib)
}

func paperURL(id int64) string { return fmt.Sprintf("/papers/%d", id) }

type papersData struct {
	Filter string
	Papers []store.Paper

	// The "+ kenrei" bookmark, built for the address this page was served on.
	Base            string
	Bookmarklet     template.URL // for the draggable link
	BookmarkletCode string       // for the copy button
}

func (h paperHandlers) list(w http.ResponseWriter, r *http.Request) error {
	filter := r.URL.Query().Get("q")
	ps, err := h.st.Papers(filter, 0)
	if err != nil {
		return err
	}
	base := "http://" + r.Host
	d := papersData{Filter: filter, Papers: ps, Base: base, Bookmarklet: bookmarkletURL(base), BookmarkletCode: Bookmarklet(base)}
	if isPartial(r) {
		return h.exec(w, "papers", "paper_rows", d)
	}
	return h.render(w, r, "papers", "papers", "Papers", d)
}

func (h paperHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := papers.Open(h.st, id)
	if err != nil {
		return err
	}
	return h.render(w, r, "paper", "papers", d.Paper.Citekey, d)
}

// ---------- add a paper ----------

func (h paperHandlers) renderForm(w http.ResponseWriter, r *http.Request, c papers.Candidate) error {
	return h.render(w, r, "paper_new", "papers", "Add a paper", c)
}

// form is the "Add a paper" form: empty, or filled in from a link or from
// the page the bookmark was clicked on. Nothing is saved until the user
// presses Add.
func (h paperHandlers) form(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	from, link := strings.TrimSpace(q.Get("from")), q.Get("link")
	var c papers.Candidate
	switch {
	case from != "":
		c = papers.FromPage(r.Context(), h.st, h.res, from, q.Get("meta"))
	case link != "":
		c = papers.FromLink(r.Context(), h.st, h.res, link)
	}
	return h.renderForm(w, r, c)
}

func (h paperHandlers) lookup(w http.ResponseWriter, r *http.Request) error {
	c := papers.FromLink(r.Context(), h.st, h.res, trimmed(r, "link"))
	if c.Existing != nil {
		return redirectWith(w, r, paperURL(c.Existing.ID), "Already in the library as %s.", c.Existing.Citekey)
	}
	return h.renderForm(w, r, c)
}

func (h paperHandlers) create(w http.ResponseWriter, r *http.Request) error {
	p := store.Paper{
		Citekey: trimmed(r, "citekey"),
		DOI:     trimmed(r, "doi"),
		Title:   trimmed(r, "title"),
		Authors: trimmed(r, "authors"),
		Year:    trimmed(r, "year"),
		Venue:   trimmed(r, "venue"),
	}
	saved, err := papers.Add(h.st, p)
	var dup *lookup.DuplicateError
	switch {
	case errors.As(err, &dup):
		return redirectWith(w, r, paperURL(dup.Existing.ID), "Already in the library as %s.", dup.Existing.Citekey)
	case err != nil:
		return h.renderForm(w, r, papers.Candidate{Link: r.FormValue("link"), Paper: p, Err: err.Error() + "."})
	}
	next := paperURL(saved.ID)
	if r.FormValue("then") == "claim" {
		next = "/claims/new?paper=" + url.QueryEscape(saved.Citekey)
	}
	return redirectWith(w, r, next, "Added %s.", saved.Citekey)
}

// ---------- import a .bib file ----------

const maxBibBytes = 64 << 20

type importData struct {
	Report *bib.Report
	File   string
	Err    string
}

func (h paperHandlers) importForm(w http.ResponseWriter, r *http.Request) error {
	return h.render(w, r, "import", "import", "Import", importData{})
}

func (h paperHandlers) importBib(w http.ResponseWriter, r *http.Request) error {
	name, data, err := readFile(r, "bib", maxBibBytes)
	if errors.Is(err, errNoFile) {
		return h.render(w, r, "import", "import", "Import", importData{Err: "Choose a .bib file exported from Mendeley."})
	}
	if err != nil {
		return err
	}
	rep, err := bib.Import(h.st, string(data))
	d := importData{File: name, Report: &rep}
	if err != nil {
		d.Err = err.Error()
	}
	return h.render(w, r, "import", "import", "Import", d)
}

// ---------- for the editor ----------

// paperJSON is one paper as the editor sees it: for citation labels,
// citekey completion and the reference list.
type paperJSON struct {
	Key     string `json:"key"`
	ID      int64  `json:"id"`
	Authors string `json:"authors"`
	Year    string `json:"year"`
	Title   string `json:"title"`
	Venue   string `json:"venue"`
	DOI     string `json:"doi"`
}

func (h paperHandlers) json(w http.ResponseWriter, r *http.Request) error {
	ps, err := h.st.Papers("", 0)
	if err != nil {
		return err
	}
	out := make([]paperJSON, 0, len(ps))
	for _, p := range ps {
		out = append(out, paperJSON{Key: p.Citekey, ID: p.ID, Authors: p.Authors, Year: p.Year, Title: p.Title, Venue: p.Venue, DOI: p.DOI})
	}
	return writeJSON(w, out)
}
