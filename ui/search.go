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
	h.handle(s, "POST /search", h.suggest("search", "results"))
	h.handle(s, "POST /write/suggest", h.suggest("document", "suggestions"))
	// Claims close to the one being typed, so a second paper can be linked
	// to an existing claim instead of duplicating it.
	h.handle(s, "POST /claims/similar", h.similar)
	h.handle(s, "GET /api/switcher", h.switcher)
}

func (h searchHandlers) page(w http.ResponseWriter, r *http.Request) error {
	return h.render(w, r, "search", "search", "Search", h.find(r, r.URL.Query().Get("q")))
}

// suggest searches for the sentence in q, labels the papers found, and shows
// the results in a template's block.
func (h searchHandlers) suggest(template, block string) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return h.exec(w, template, block, h.find(r, r.FormValue("q")))
	}
}

func (h searchHandlers) find(r *http.Request, sentence string) claims.Matches {
	if h.stance == nil { // not h.stance itself: a nil *Runtime is not a nil Judge
		return claims.Suggest(r.Context(), h.st, nil, sentence)
	}
	return claims.Suggest(r.Context(), h.st, h.stance, sentence)
}

func (h searchHandlers) similar(w http.ResponseWriter, r *http.Request) error {
	return h.exec(w, "claim_new", "similar", claims.Search(h.st, r.FormValue("text")))
}

func (h searchHandlers) switcher(w http.ResponseWriter, r *http.Request) error {
	items, err := switcher.Items(h.st)
	if err != nil {
		return err
	}
	return writeJSON(w, items)
}
