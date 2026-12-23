// Package ui is kenrei's browser interface: server-rendered HTML with htmx
// for live search, styled by Pico's classless CSS. Everything, including
// htmx and Pico, is embedded so it runs offline.
//
// Handlers here are shims. Each one reads its arguments from the request,
// calls a function that knows nothing about HTTP (in app/, or a query in
// store/), and writes down the answer. There is one file, and one small
// handler type, per feature.
package ui

import (
	"embed"
	"io/fs"
	"log"
	"net/http"

	"github.com/ShashankRaoCoding/kenrei/app/counts"
	"github.com/ShashankRaoCoding/kenrei/app/figures"
	"github.com/ShashankRaoCoding/kenrei/challenge"
	"github.com/ShashankRaoCoding/kenrei/flow"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/pubmed"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/store"
)

//go:embed static
var staticFS embed.FS

// UI is the browser interface to one library.
type UI struct {
	*view
	flow *flow.Runtime // runs flows; nil until UseFlow
}

// New prepares the interface to st, logging to logger.
func New(st *store.Store, logger *log.Logger) (*UI, error) {
	if st != nil {
		if err := counts.Reset(st); err != nil {
			return nil, err
		}
	}
	pages, err := parsePages()
	if err != nil {
		return nil, err
	}
	return &UI{view: &view{st: st, log: logger, pages: pages}}, nil
}

// UseFlow turns on Flow, with kenryu run by rt. Call it before Routes.
func (u *UI) UseFlow(rt *flow.Runtime) { u.flow = rt }

// UseStance turns on labels for suggestions, given by rt, and holds every
// page until it is set up. Call it before Routes.
func (u *UI) UseStance(rt *stance.Runtime) { u.stance = rt }

// Routes registers every feature's handlers on s.
func (u *UI) Routes(s *server.Server) {
	static, _ := fs.Sub(staticFS, "static")
	s.Mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	res := &lookup.Resolver{}
	setupHandlers{u.view}.routes(s)
	searchHandlers{u.view}.routes(s)
	claimHandlers{u.view}.routes(s)
	evidenceHandlers{u.view, &challenge.Client{}, res}.routes(s)
	paperHandlers{u.view, res}.routes(s)
	draftHandlers{u.view}.routes(s)
	imageHandlers{u.view}.routes(s)
	deckHandlers{u.view}.routes(s)
	countHandlers{u.view, counts.NewRunner(u.st, &pubmed.Client{}, u.log), res}.routes(s)
	flowHandlers{u.view, u.figures(), u.flow}.routes(s)
}

func (u *UI) figures() *figures.Figures {
	if u.flow == nil {
		return figures.New(u.st, nil)
	}
	return figures.New(u.st, u.flow)
}
