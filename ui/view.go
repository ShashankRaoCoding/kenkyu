package ui

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/store"
)

//go:embed templates/*.html
var templateFS embed.FS

// view is what every handler shares: the library, the log and the templates.
type view struct {
	st    *store.Store
	log   *log.Logger
	pages map[string]*template.Template

	stance *stance.Runtime // labels suggestions; nil until UseStance
}

// shared are the templates every page is built on.
var shared = []string{"templates/layout.html", "templates/partials.html"}

// parsePages reads each page's template on top of the shared ones, by name:
// templates/claim.html is "claim".
func parsePages() (map[string]*template.Template, error) {
	base, err := template.New("").Funcs(funcs).ParseFS(templateFS, shared...)
	if err != nil {
		return nil, err
	}
	files, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, f := range files {
		if slices.Contains(shared, f) {
			continue
		}
		t, err := template.Must(base.Clone()).ParseFS(templateFS, f)
		if err != nil {
			return nil, err
		}
		pages[strings.TrimSuffix(path.Base(f), ".html")] = t
	}
	return pages, nil
}

// page is what the layout shows around a page's own Data.
type page struct {
	Title string
	Nav   string // which sidebar entry is current
	Data  any
	Flash string
	sidebar
}

// sidebar is the library beside every page, and the top bar's breadcrumb.
type sidebar struct {
	Path    string // the request path, to mark the current link
	Section section
	Counts  struct{ Papers, Claims, Links int }
	Docs    []store.Document // titles only
	Decks   []store.Deck     // titles only
}

type section struct{ Name, URL string }

// sections names the breadcrumb root for each sidebar entry.
var sections = map[string]section{
	"write":  {"Write", "/write"},
	"search": {"Search", "/"},
	"add":    {"Claims", "/claims"},
	"claims": {"Claims", "/claims"},
	"papers": {"Papers", "/papers"},
	"import": {"Import", "/import"},
	"count":  {"Count", "/count"},
	"flows":  {"Flows", "/flows"},
	"flow":   {"Flows", "/flows"},
	"decks":  {"Decks", "/decks"},
	"deck":   {"Decks", "/decks"},
}

func (v *view) sidebar(path, nav string) sidebar {
	s := sidebar{Path: path, Section: sections[nav]}
	s.Counts.Papers, s.Counts.Claims, s.Counts.Links, _ = v.st.Counts()
	s.Docs, _ = v.st.Documents()
	s.Decks, _ = v.st.Decks()
	return s
}

// render writes a whole page inside the layout.
func (v *view) render(w http.ResponseWriter, r *http.Request, name, nav, title string, data any) error {
	return v.exec(w, name, "layout", page{
		Title: title, Nav: nav, Data: data, Flash: r.URL.Query().Get("flash"), sidebar: v.sidebar(r.URL.Path, nav),
	})
}

// exec writes one block of a page's template: the "layout", or a part of the
// page for htmx to swap in.
func (v *view) exec(w http.ResponseWriter, name, block string, data any) error {
	t, ok := v.pages[name]
	if !ok {
		return fmt.Errorf("no template %s", name)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, block, data); err != nil {
		v.log.Printf("template %s/%s: %v", name, block, err) // too late to answer with an error
	}
	return nil
}
