package ui

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/claims"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// claimHandlers serves the claims and their links to papers.
type claimHandlers struct{ *view }

func (h claimHandlers) routes(s *server.Server) {
	h.handle(s, "GET /claims", h.list)
	h.handle(s, "GET /claims/new", h.form)
	h.handle(s, "POST /claims", h.create)
	h.handle(s, "GET /claims/{id}", withID(h.page))
	h.handle(s, "POST /claims/{id}", withID(h.update))
	h.handle(s, "POST /claims/{id}/delete", withID(h.delete))
	h.handle(s, "POST /claims/{id}/links", withID(h.addLink))
	h.handle(s, "POST /links/{id}/delete", withID(h.deleteLink))
}

func claimURL(id int64) string { return fmt.Sprintf("/claims/%d", id) }

type claimsData struct {
	Tag    string
	Claims []store.Claim
}

func (h claimHandlers) list(w http.ResponseWriter, r *http.Request) error {
	tag := r.URL.Query().Get("tag")
	cs, err := h.st.Claims(tag, 0)
	if err != nil {
		return err
	}
	return h.render(w, r, "claims", "claims", "Claims", claimsData{Tag: tag, Claims: cs})
}

func (h claimHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := claims.Open(h.st, id)
	if err != nil {
		return err
	}
	return h.render(w, r, "claim", "claims", "Claim", d)
}

// claimForm is the "Add claim" form as typed so far.
type claimForm struct {
	Text string
	Tags string
	claims.Evidence
	Papers []store.Paper // to pick from
	Err    string
}

func (h claimHandlers) form(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	return h.renderForm(w, r, claimForm{Text: q.Get("text"), Tags: q.Get("tags"), Evidence: claims.Evidence{Paper: q.Get("paper")}})
}

func (h claimHandlers) renderForm(w http.ResponseWriter, r *http.Request, f claimForm) error {
	papers, err := h.st.Papers("", 0)
	if err != nil {
		return err
	}
	f.Papers = papers
	if f.Type == "" {
		f.Type = "supports"
	}
	return h.render(w, r, "claim_new", "add", "Add claim", f)
}

func (h claimHandlers) create(w http.ResponseWriter, r *http.Request) error {
	f := claimForm{Text: trimmed(r, "text"), Tags: r.FormValue("tags"), Evidence: evidenceFrom(r)}
	id, err := claims.Create(h.st, f.Text, f.Tags, f.Evidence)
	if problem.KindOf(err) == problem.Invalid {
		f.Err = err.Error()
		return h.renderForm(w, r, f)
	}
	if err != nil {
		return err
	}
	if r.FormValue("then") == "another" {
		// keep the paper and tags: you usually add several claims per paper
		next := "/claims/new?paper=" + url.QueryEscape(f.Paper) + "&tags=" + url.QueryEscape(store.NormaliseTags(f.Tags))
		return redirectWith(w, r, next, "Saved claim #%d.", id)
	}
	return redirectWith(w, r, claimURL(id), "Claim saved.")
}

// evidenceFrom reads the fields that say how a paper bears on a claim.
func evidenceFrom(r *http.Request) claims.Evidence {
	return claims.Evidence{
		Paper: citekeyFromPicker(r.FormValue("paper")),
		Type:  r.FormValue("type"),
		Page:  r.FormValue("page"),
		Quote: r.FormValue("quote"),
	}
}

// citekeyFromPicker accepts "key" or "key — title" from the datalist input.
func citekeyFromPicker(v string) string {
	key, _, _ := strings.Cut(strings.TrimSpace(v), " — ")
	return strings.TrimSpace(key)
}

func (h claimHandlers) update(w http.ResponseWriter, r *http.Request, id int64) error {
	c := store.Claim{ID: id, Text: r.FormValue("text"), Tags: r.FormValue("tags"), Note: r.FormValue("note")}
	if err := h.st.UpdateClaim(c); err != nil {
		return err
	}
	return redirectWith(w, r, claimURL(id), "Saved.")
}

func (h claimHandlers) delete(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.DeleteClaim(id); err != nil {
		return err
	}
	return redirectWith(w, r, "/claims", "Deleted claim #%d.", id)
}

func (h claimHandlers) addLink(w http.ResponseWriter, r *http.Request, id int64) error {
	ev, err := claims.AddEvidence(h.st, id, evidenceFrom(r))
	if err != nil {
		return redirectWith(w, r, claimURL(id), "%v", err)
	}
	return redirectWith(w, r, claimURL(id), "Linked %s (%s).", ev.Paper, ev.Type)
}

func (h claimHandlers) deleteLink(w http.ResponseWriter, r *http.Request, id int64) error {
	back := r.FormValue("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/claims" // only ever back to a page of kenrei's
	}
	if err := h.st.DeleteLink(id); err != nil {
		return err
	}
	return redirectWith(w, r, back, "Link removed.")
}
