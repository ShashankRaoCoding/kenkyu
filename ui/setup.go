package ui

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/stance"
)

// setupHandlers serves the page shown while tenbin is installed and loaded.
// Other pages wait behind it, so nobody starts work that is not ready yet.
type setupHandlers struct{ *view }

func (h setupHandlers) routes(s *server.Server) {
	if h.stance == nil {
		return
	}
	h.handle(s, "GET /setup", h.page)
	h.handle(s, "GET /setup/status", h.status)
	h.handle(s, "POST /setup/install", h.then(h.stance.Install))
	h.handle(s, "POST /setup/retry", h.then(h.stance.Retry))
	h.handle(s, "POST /setup/skip", h.skip)
}

type setupData struct {
	stance.Status
	Next string // the page to go on to
}

func setupURL(next string) string { return "/setup?next=" + url.QueryEscape(next) }

// held reports whether r asks for a page that must wait for set-up. Only
// opening a page waits: a document already open in a tab when kenrei was
// restarted goes on saving.
func (v *view) held(r *http.Request) bool {
	return v.stance != nil && r.Method == http.MethodGet &&
		strings.Contains(r.Header.Get("Accept"), "text/html") &&
		r.URL.Path != "/setup" && !strings.HasPrefix(r.URL.Path, "/setup/") &&
		v.stance.Status().Holding()
}

func (h setupHandlers) data(r *http.Request) setupData {
	next := r.FormValue("next")
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, `/\`) {
		next = "/" // only ever on to a page of kenrei's
	}
	return setupData{Status: h.stance.Status(), Next: next}
}

func (h setupHandlers) page(w http.ResponseWriter, r *http.Request) error {
	return h.exec(w, "setup", "setup", h.data(r))
}

// status answers the page's polling: with nothing while the stage it shows is
// still right, with the new stage when it changes, and on to kenrei when done.
func (h setupHandlers) status(w http.ResponseWriter, r *http.Request) error {
	d := h.data(r)
	switch {
	case d.Stage == stance.Ready:
		return redirect(w, r, d.Next)
	case string(d.Stage) == r.FormValue("stage"):
		return noContent(w)
	}
	return h.exec(w, "setup", "setup_stage", d)
}

// then does something to tenbin and shows the stage it is at after that.
func (h setupHandlers) then(do func()) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		do()
		return h.exec(w, "setup", "setup_stage", h.data(r))
	}
}

func (h setupHandlers) skip(w http.ResponseWriter, r *http.Request) error {
	h.stance.Wave()
	return redirect(w, r, h.data(r).Next)
}
