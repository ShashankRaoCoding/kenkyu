package ui

import (
	"net/http"

	"github.com/ShashankRaoCoding/kenrei/app/evidence"
	"github.com/ShashankRaoCoding/kenrei/challenge"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/server"
)

// evidenceHandlers serves "Look for evidence against this claim".
type evidenceHandlers struct {
	*view
	pubmed *challenge.Client
	res    *lookup.Resolver
}

func (h evidenceHandlers) routes(s *server.Server) {
	h.handle(s, "GET /claims/{id}/challenge", withID(h.page))
	h.handle(s, "GET /claims/{id}/challenge/results", withID(h.results))
	h.handle(s, "POST /claims/{id}/challenge/link", withID(h.link))
}

func (h evidenceHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	c, err := h.st.ClaimByID(id)
	if err != nil {
		return err
	}
	return h.render(w, r, "challenge", "claims", "Evidence against", evidence.Blank(c, r.URL.Query().Get("q")))
}

func (h evidenceHandlers) results(w http.ResponseWriter, r *http.Request, id int64) error {
	c, err := h.st.ClaimByID(id)
	if err != nil {
		return err
	}
	found, err := evidence.Find(r.Context(), h.st, h.pubmed, c, r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	return h.exec(w, "challenge", "challenge_results", found)
}

func (h evidenceHandlers) link(w http.ResponseWriter, r *http.Request, id int64) error {
	if _, err := h.st.ClaimByID(id); err != nil {
		return err
	}
	linked := evidence.Link(r.Context(), h.st, h.res, id, trimmed(r, "pmid"), r.FormValue("type"), r.FormValue("quote"))
	return h.exec(w, "challenge", "challenge_linked", linked)
}
