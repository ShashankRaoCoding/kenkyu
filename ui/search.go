package ui

import (
	"net/http"

	"github.com/ShashankRaoCoding/kenrei/app/claims"
	"github.com/ShashankRaoCoding/kenrei/app/switcher"
	"github.com/ShashankRaoCoding/kenrei/server"
)

// searchHandlers finds claims for a sentence, on Search and wherever else a
// sentence is being typed, and lists places for the quick switcher.
type searchHandlers struct{ *view }

func (h searchHandlers) routes(s *server.Server) {
	h.handle(s, "GET /{$}", h.page)
	h.handle(s, "POST /search", h.matches("q", "search", "results"))
	h.handle(s, "POST /write/suggest", h.matches("q", "document", "suggestions"))
	// Claims close to the one being typed, so a second paper can be linked
	// to an existing claim instead of duplicating it.
	h.handle(s, "POST /claims/similar", h.matches("text", "claim_new", "similar"))
	h.handle(s, "GET /api/switcher", h.switcher)
}

func (h searchHandlers) page(w http.ResponseWriter, r *http.Request) error {
	return h.render(w, r, "search", "search", "Search", claims.Search(h.st, r.URL.Query().Get("q")))
}

// matches searches for the sentence in a form field and shows the results in
// a template's block.
func (h searchHandlers) matches(field, template, block string) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return h.exec(w, template, block, claims.Search(h.st, r.FormValue(field)))
	}
}

func (h searchHandlers) switcher(w http.ResponseWriter, r *http.Request) error {
	items, err := switcher.Items(h.st)
	if err != nil {
		return err
	}
	return writeJSON(w, items)
}
