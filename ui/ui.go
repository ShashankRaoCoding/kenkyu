// Package ui is kenkyu's browser interface: server-rendered HTML with htmx
// for live search, styled by Pico's classless CSS. Everything, including
// htmx and Pico, is embedded so it runs offline.
package ui

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenkyu/bib"
	"github.com/ShashankRaoCoding/kenkyu/challenge"
	"github.com/ShashankRaoCoding/kenkyu/flow"
	"github.com/ShashankRaoCoding/kenkyu/lookup"
	"github.com/ShashankRaoCoding/kenkyu/pubmed"
	"github.com/ShashankRaoCoding/kenkyu/search"
	"github.com/ShashankRaoCoding/kenkyu/server"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type UI struct {
	st     *store.Store
	pages  map[string]*template.Template
	log    *log.Logger
	res    *lookup.Resolver  // used only by "Add a paper" lookups
	pubmed *challenge.Client // used only by "Evidence against"

	countClient *pubmed.Client // used by the Count page
	counts      countJobs

	flow    *flow.Runtime // runs flows; nil until UseFlow
	figErrs figErrors     // why figures could not be drawn
}

var funcs = template.FuncMap{
	"highlight":  search.HighlightHTML,
	"linkTypes":  func() []string { return store.LinkTypes },
	"groupLinks": func(ls []store.Link) []LinkGroup { return groupLinks(ls) },
	"citekeys": func(ls []store.Link) string {
		keys := make([]string, 0, len(ls))
		for _, l := range ls {
			keys = append(keys, l.Paper.Citekey)
		}
		return strings.Join(keys, ", ")
	},
	"supporting": func(ls []store.Link) []store.Link {
		var out []store.Link
		for _, l := range ls {
			if l.Type != "contradicts" {
				out = append(out, l)
			}
		}
		return out
	},
	"slug": func(s string) string { return strings.ReplaceAll(s, " ", "-") },
	"plural": func(n int, one, many string) string {
		return fmt.Sprintf("%d %s", n, map[bool]string{true: one, false: many}[n == 1])
	},
	"short": func(s string, n int) string {
		r := []rune(s)
		if len(r) <= n {
			return s
		}
		return string(r[:n-1]) + "…"
	},
	"firstAuthor": func(authors string) string {
		first := strings.TrimSpace(strings.SplitN(authors, ";", 2)[0])
		if strings.Contains(authors, ";") {
			return strings.SplitN(first, ",", 2)[0] + " et al."
		}
		return strings.SplitN(first, ",", 2)[0]
	},
	"query":      url.QueryEscape,
	"evidence":   challenge.EvidenceHTML,
	"join":       strings.Join,
	"countModes": func() any { return countModes },
	"modeLabel":  modeLabel,
	"bar": func(pct float64) template.CSS { // width of a ratio bar
		return template.CSS(fmt.Sprintf("width: %.1f%%", pct))
	},
}

// LinkGroup is the links of one type, for "grouped by link type" views.
type LinkGroup struct {
	Type  string
	Links []store.Link
}

func groupLinks(ls []store.Link) []LinkGroup {
	var out []LinkGroup
	for _, t := range store.LinkTypes {
		g := LinkGroup{Type: t}
		for _, l := range ls {
			if l.Type == t {
				g.Links = append(g.Links, l)
			}
		}
		if len(g.Links) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func New(st *store.Store, logger *log.Logger) (*UI, error) {
	u := &UI{st: st, pages: map[string]*template.Template{}, log: logger, res: &lookup.Resolver{}, pubmed: &challenge.Client{}, countClient: &pubmed.Client{}}
	// No count can be running yet; any marked running were cut off when
	// kenkyu last stopped.
	if st != nil {
		if err := st.StopRunningCounts(); err != nil {
			return nil, err
		}
	}
	base, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/partials.html")
	if err != nil {
		return nil, err
	}
	for _, page := range []string{"search", "claims", "claim", "claim_new", "papers", "paper", "paper_new", "import", "write", "document", "challenge", "count", "count_run", "flows", "flow", "decks", "deck", "present"} {
		t, err := template.Must(base.Clone()).ParseFS(templateFS, "templates/"+page+".html")
		if err != nil {
			return nil, err
		}
		u.pages[page] = t
	}
	return u, nil
}

// Routes registers every handler on s.
func (u *UI) Routes(s *server.Server) {
	static, _ := fs.Sub(staticFS, "static")
	s.Mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	s.Handle("GET /{$}", u.searchPage)
	s.Handle("POST /search", u.searchResults)

	s.Handle("GET /claims", u.claimsPage)
	s.Handle("GET /claims/new", u.newClaimPage)
	s.Handle("POST /claims", u.createClaim)
	s.Handle("POST /claims/similar", u.similarClaims)
	s.Handle("GET /claims/{id}", u.claimPage)
	s.Handle("POST /claims/{id}", u.updateClaim)
	s.Handle("POST /claims/{id}/delete", u.deleteClaim)
	s.Handle("POST /claims/{id}/links", u.addLink)
	s.Handle("POST /links/{id}/delete", u.deleteLink)
	s.Handle("GET /claims/{id}/challenge", u.challengePage)
	s.Handle("GET /claims/{id}/challenge/results", u.challengeResults)
	s.Handle("POST /claims/{id}/challenge/link", u.challengeLink)

	s.Handle("GET /papers", u.papersPage)
	s.Handle("GET /papers/new", u.newPaperPage)
	s.Handle("POST /papers/lookup", u.lookupPaper)
	s.Handle("POST /papers", u.createPaper)
	s.Handle("GET /papers/{id}", u.paperPage)

	s.Handle("GET /write", u.writeList)
	s.Handle("POST /write", u.createDocument)
	s.Handle("POST /write/suggest", u.suggest)
	s.Handle("POST /write/import", u.importDocument)
	s.Handle("POST /images", u.uploadImage)
	s.Handle("GET /images/{id}", u.serveImage)
	s.Handle("POST /write/check", u.checkSentences)
	s.Handle("GET /write/{id}", u.documentPage)
	s.Handle("POST /write/{id}", u.saveDocument)
	s.Handle("POST /write/{id}/delete", u.deleteDocument)
	s.Handle("GET /write/{id}/download", u.downloadDocument)
	s.Handle("GET /write/{id}/download.docx", u.downloadDocxDocument)
	s.Handle("GET /write/{id}/download-docx", u.downloadDocxDocument)
	s.Handle("GET /write/{id}/download.pdf", u.downloadPdfDocument)
	s.Handle("GET /write/{id}/download-pdf", u.downloadPdfDocument)
	s.Handle("GET /api/papers", u.papersJSON)
	s.Handle("GET /api/switcher", u.switcherJSON)

	s.Handle("GET /count", u.countPage)
	s.Handle("POST /count", u.startCount)
	s.Handle("GET /count/{id}", u.countRunPage)
	s.Handle("GET /count/{id}/status", u.countStatus)
	s.Handle("POST /count/{id}/stop", u.stopCount)
	s.Handle("POST /count/{id}/delete", u.deleteCount)
	s.Handle("POST /count/{id}/add", u.addCountPaper)
	s.Handle("GET /count/{id}/summary.csv", u.countCSV)
	s.Handle("GET /count/{id}/papers.csv", u.countCSV)

	s.Handle("GET /flows", u.flowsPage)
	s.Handle("POST /flows", u.createFlow)
	s.Handle("GET /flows/{id}", u.flowPage)
	s.Handle("GET /flows/{id}/graph", u.flowGraph)
	s.Handle("POST /flows/{id}/graph", u.saveFlowGraph)
	s.Handle("POST /flows/{id}/rename", u.renameFlow)
	s.Handle("POST /flows/{id}/delete", u.deleteFlow)
	s.Handle("POST /flows/{id}/freeze", u.freezeFlow)
	s.Handle("GET /api/flows", u.flowsJSON)
	s.Handle("GET /api/flows/{id}/nodes", u.flowNodesJSON)
	s.Handle("GET /fig/{ref}/{file}", u.figure)
	if u.flow != nil {
		s.Mux.Handle("/kenryu/", u.flow.Proxy("/kenryu"))
	} else {
		s.Handle("/kenryu/", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, errFlowOff.Error(), http.StatusServiceUnavailable)
		})
	}

	s.Handle("GET /decks", u.decksPage)
	s.Handle("POST /decks", u.createDeck)
	s.Handle("POST /decks/import", u.importDeck)
	s.Handle("GET /decks/{id}", u.deckPage)
	s.Handle("GET /decks/{id}/present", u.presentPage)
	s.Handle("POST /decks/{id}/scene", u.saveDeckScene)
	s.Handle("POST /decks/{id}/rename", u.renameDeck)
	s.Handle("POST /decks/{id}/style", u.setDeckStyle)
	s.Handle("POST /decks/{id}/delete", u.deleteDeck)
	s.Handle("GET /decks/{id}/frames", u.deckFrameHashes)
	s.Handle("POST /decks/{id}/frames", u.saveDeckFrames)
	s.Handle("GET /decks/{id}/draft", u.deckDraft)
	s.Handle("GET /decks/{id}/export.pdf", u.deckPDF)
	s.Handle("GET /deck/{id}/{file}", u.deckFramePNG)
	s.Handle("POST /api/cite", u.citeJSON)

	s.Handle("GET /import", u.importPage)
	s.Handle("POST /import", u.importBib)
}

// ---------- helpers ----------

type page struct {
	Title  string
	Nav    string
	Counts struct{ Papers, Claims, Links int }
	Data   any
	Flash  string
	Error  string

	// For the sidebar and the top bar.
	Path    string           // the request path, to mark the current link
	Docs    []store.Document // listed in the sidebar (titles only)
	Decks   []store.Deck     // listed in the sidebar (titles only)
	Section struct{ Name, URL string }
}

// sections names the breadcrumb root for each sidebar entry.
var sections = map[string]struct{ Name, URL string }{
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

func (u *UI) render(w http.ResponseWriter, r *http.Request, name, nav, title string, data any) {
	p := page{Title: title, Nav: nav, Data: data, Flash: r.URL.Query().Get("flash"), Path: r.URL.Path}
	p.Counts.Papers, p.Counts.Claims, p.Counts.Links, _ = u.st.Counts()
	p.Docs, _ = u.st.Documents()
	p.Decks, _ = u.st.Decks()
	p.Section = sections[nav]
	u.exec(w, name, "layout", p)
}

func (u *UI) partial(w http.ResponseWriter, name, block string, data any) {
	u.exec(w, name, block, data)
}

func (u *UI) exec(w http.ResponseWriter, name, block string, data any) {
	t, ok := u.pages[name]
	if !ok {
		http.Error(w, "no template "+name, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, block, data); err != nil {
		u.log.Printf("template %s/%s: %v", name, block, err)
	}
}

func (u *UI) fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	if errors.Is(err, store.ErrNotFound) {
		code = http.StatusNotFound
	}
	u.log.Printf("error: %v", err)
	http.Error(w, err.Error(), code)
}

// redirect works for plain forms and for htmx requests.
func redirect(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func withFlash(path, msg string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "flash=" + url.QueryEscape(msg)
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// ---------- search ----------

type searchData struct {
	Query search.Query
	Hits  []store.Hit
	Err   string
}

func (u *UI) runSearch(sentence string) searchData {
	d := searchData{Query: search.Parse(sentence)}
	if d.Query.Match == "" {
		return d
	}
	hits, err := u.st.Search(d.Query.Match, 10)
	if err != nil {
		d.Err = err.Error()
	}
	d.Hits = hits
	return d
}

func (u *UI) searchPage(w http.ResponseWriter, r *http.Request) {
	u.render(w, r, "search", "search", "Search", u.runSearch(r.URL.Query().Get("q")))
}

func (u *UI) searchResults(w http.ResponseWriter, r *http.Request) {
	u.partial(w, "search", "results", u.runSearch(r.FormValue("q")))
}

// ---------- claims ----------

type claimsData struct {
	Tag    string
	Claims []store.Claim
}

func (u *UI) claimsPage(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	cs, err := u.st.Claims(tag, 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, r, "claims", "claims", "Claims", claimsData{Tag: tag, Claims: cs})
}

type claimData struct {
	Claim  store.Claim
	Links  []store.Link
	Papers []store.Paper // for the add-paper picker
}

func (u *UI) claimPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	c, err := u.st.ClaimByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	links, err := u.st.LinksForClaims(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	papers, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, r, "claim", "claims", "Claim", claimData{Claim: c, Links: links[id], Papers: papers})
}

type newClaimData struct {
	Paper  string // citekey
	Text   string
	Tags   string
	Type   string
	Page   string
	Quote  string
	Papers []store.Paper
	Err    string
}

func (u *UI) newClaimPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	u.renderNewClaim(w, r, newClaimData{Paper: q.Get("paper"), Text: q.Get("text"), Tags: q.Get("tags"), Type: "supports"})
}

func (u *UI) renderNewClaim(w http.ResponseWriter, r *http.Request, d newClaimData) {
	papers, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	d.Papers = papers
	if d.Type == "" {
		d.Type = "supports"
	}
	u.render(w, r, "claim_new", "add", "Add claim", d)
}

// citekeyFromPicker accepts "key" or "key — title" from the datalist input.
func citekeyFromPicker(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, " — "); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

func (u *UI) createClaim(w http.ResponseWriter, r *http.Request) {
	d := newClaimData{
		Paper: citekeyFromPicker(r.FormValue("paper")),
		Text:  strings.TrimSpace(r.FormValue("text")),
		Tags:  r.FormValue("tags"),
		Type:  r.FormValue("type"),
		Page:  r.FormValue("page"),
		Quote: r.FormValue("quote"),
	}
	reshow := func(msg string) {
		d.Err = msg
		u.renderNewClaim(w, r, d)
	}
	if d.Text == "" {
		reshow("Type the claim.")
		return
	}
	if !store.ValidLinkType(d.Type) {
		reshow("Pick how the paper relates to the claim.")
		return
	}
	var paper store.Paper
	if d.Paper != "" {
		p, err := u.st.PaperByCitekey(d.Paper)
		if err != nil {
			reshow(fmt.Sprintf("No paper with citekey %q. Import it first, or leave the paper empty.", d.Paper))
			return
		}
		paper = p
	}
	tx, err := u.st.Begin()
	if err != nil {
		u.fail(w, err)
		return
	}
	defer tx.Rollback()
	id, err := tx.CreateClaim(store.Claim{Text: d.Text, Tags: d.Tags})
	if err != nil {
		reshow(err.Error())
		return
	}
	if paper.ID != 0 {
		if err := tx.AddLink(store.Link{ClaimID: id, PaperID: paper.ID, Type: d.Type, Page: d.Page, Quote: d.Quote}); err != nil {
			reshow(err.Error())
			return
		}
	}
	if err := tx.Commit(); err != nil {
		u.fail(w, err)
		return
	}
	if r.FormValue("then") == "another" {
		// keep the paper and tags: you usually add several claims per paper
		next := "/claims/new?paper=" + url.QueryEscape(d.Paper) + "&tags=" + url.QueryEscape(store.NormaliseTags(d.Tags))
		redirect(w, r, withFlash(next, fmt.Sprintf("Saved claim #%d.", id)))
		return
	}
	redirect(w, r, withFlash(fmt.Sprintf("/claims/%d", id), "Claim saved."))
}

// similarClaims shows existing claims close to the one being typed, so a
// second paper can be linked to an existing claim instead of duplicating it.
func (u *UI) similarClaims(w http.ResponseWriter, r *http.Request) {
	u.partial(w, "claim_new", "similar", u.runSearch(r.FormValue("text")))
}

func (u *UI) updateClaim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	c := store.Claim{ID: id, Text: r.FormValue("text"), Tags: r.FormValue("tags"), Note: r.FormValue("note")}
	if err := u.st.UpdateClaim(c); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash(fmt.Sprintf("/claims/%d", id), "Saved."))
}

func (u *UI) deleteClaim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.DeleteClaim(id); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash("/claims", fmt.Sprintf("Deleted claim #%d.", id)))
}

func (u *UI) addLink(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	back := fmt.Sprintf("/claims/%d", id)
	key := citekeyFromPicker(r.FormValue("paper"))
	p, err := u.st.PaperByCitekey(key)
	if err != nil {
		redirect(w, r, withFlash(back, fmt.Sprintf("No paper with citekey %q.", key)))
		return
	}
	typ := r.FormValue("type")
	if typ == "" {
		typ = "supports"
	}
	l := store.Link{ClaimID: id, PaperID: p.ID, Type: typ, Page: r.FormValue("page"), Quote: r.FormValue("quote")}
	if err := u.st.AddLink(l); err != nil {
		redirect(w, r, withFlash(back, err.Error()))
		return
	}
	redirect(w, r, withFlash(back, fmt.Sprintf("Linked %s (%s).", p.Citekey, typ)))
}

func (u *UI) deleteLink(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	back := r.FormValue("back")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") {
		back = "/claims"
	}
	if err := u.st.DeleteLink(id); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash(back, "Link removed."))
}

// ---------- papers ----------

type papersData struct {
	Filter string
	Papers []store.Paper

	// The "+ kenkyu" bookmark, built for the address this page was served on.
	Base            string
	Bookmarklet     template.URL // for the draggable link
	BookmarkletCode string       // for the copy button
}

func (u *UI) papersPage(w http.ResponseWriter, r *http.Request) {
	f := r.URL.Query().Get("q")
	ps, err := u.st.Papers(f, 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	d := papersData{Filter: f, Papers: ps, Base: "http://" + r.Host}
	d.Bookmarklet, d.BookmarkletCode = bookmarkletURL(d.Base), Bookmarklet(d.Base)
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		u.partial(w, "papers", "paper_rows", d)
		return
	}
	u.render(w, r, "papers", "papers", "Papers", d)
}

type paperData struct {
	Paper  store.Paper
	Groups []LinkGroup
	Total  int
}

func (u *UI) paperPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	p, err := u.st.PaperByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	links, err := u.st.LinksForPaper(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, r, "paper", "papers", p.Citekey, paperData{Paper: p, Groups: groupLinks(links), Total: len(links)})
}

// ---------- add a paper from a link ----------

type newPaperData struct {
	Link     string
	Paper    store.Paper
	Found    bool   // filled from a lookup
	Source   string // where the lookup found it
	Existing *store.Paper
	Err      string
}

func (u *UI) renderNewPaper(w http.ResponseWriter, r *http.Request, d newPaperData) {
	u.render(w, r, "paper_new", "papers", "Add a paper", d)
}

func (u *UI) newPaperPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// Sent by the "+ kenkyu" bookmarklet: the page's address and its meta tags.
	// This only fills in the form; nothing is saved until the user presses Add.
	if from := strings.TrimSpace(q.Get("from")); from != "" {
		d := newPaperData{Link: from}
		u.fromPageInto(r.Context(), &d, q.Get("meta"))
		u.renderNewPaper(w, r, d)
		return
	}
	d := newPaperData{Link: q.Get("link")}
	if d.Link != "" {
		u.lookupInto(r.Context(), &d)
	}
	u.renderNewPaper(w, r, d)
}

// fromPageInto fills d from the meta tags the bookmarklet sent. If they hold
// nothing usable, it falls back to an ordinary lookup of the page's address.
func (u *UI) fromPageInto(ctx context.Context, d *newPaperData, meta string) {
	pm, ok := lookup.PageMeta(meta)
	if !ok {
		u.lookupInto(ctx, d)
		return
	}
	if pm.DOI != "" && u.markExisting(d, pm.DOI) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	m, err := u.res.FromPage(ctx, d.Link, meta)
	if m.DOI != "" && u.markExisting(d, m.DOI) {
		return
	}
	d.Paper = lookup.ToPaper(u.st, m)
	if err != nil {
		d.Err = err.Error() + "."
		return
	}
	d.Found, d.Source = true, m.Source
}

func (u *UI) lookupPaper(w http.ResponseWriter, r *http.Request) {
	d := newPaperData{Link: strings.TrimSpace(r.FormValue("link"))}
	u.lookupInto(r.Context(), &d)
	if d.Existing != nil && d.Err == "" {
		redirect(w, r, withFlash(fmt.Sprintf("/papers/%d", d.Existing.ID),
			fmt.Sprintf("Already in the library as %s.", d.Existing.Citekey)))
		return
	}
	u.renderNewPaper(w, r, d)
}

// lookupInto resolves d.Link and fills d. A DOI already in the library is
// spotted before going online.
func (u *UI) lookupInto(ctx context.Context, d *newPaperData) {
	ref, err := lookup.ParseRef(d.Link)
	if err != nil {
		d.Err = err.Error()
		return
	}
	if ref.Kind == lookup.KindDOI && u.markExisting(d, ref.ID) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	m, err := u.res.Resolve(ctx, ref)
	if m.DOI != "" && u.markExisting(d, m.DOI) {
		return
	}
	d.Paper = lookup.ToPaper(u.st, m)
	if err != nil {
		d.Err = "Could not look that up: " + err.Error() + "."
		if ref.Kind == lookup.KindURL || m.Title == "" {
			d.Paper.Citekey = "" // no author or year to build one from
		}
		return
	}
	d.Found, d.Source = true, m.Source
}

func (u *UI) markExisting(d *newPaperData, doi string) bool {
	same, err := u.st.PapersByDOI(doi)
	if err != nil || len(same) == 0 {
		return false
	}
	d.Existing = &same[0]
	return true
}

func (u *UI) createPaper(w http.ResponseWriter, r *http.Request) {
	p := store.Paper{
		Citekey: strings.TrimSpace(r.FormValue("citekey")),
		DOI:     strings.TrimSpace(r.FormValue("doi")),
		Title:   strings.TrimSpace(r.FormValue("title")),
		Authors: strings.TrimSpace(r.FormValue("authors")),
		Year:    strings.TrimSpace(r.FormValue("year")),
		Venue:   strings.TrimSpace(r.FormValue("venue")),
	}
	err := lookup.AddPaper(u.st, p)
	var dup *lookup.DuplicateError
	switch {
	case errors.As(err, &dup):
		redirect(w, r, withFlash(fmt.Sprintf("/papers/%d", dup.Existing.ID), "Already in the library as "+dup.Existing.Citekey+"."))
		return
	case err != nil:
		u.renderNewPaper(w, r, newPaperData{Link: r.FormValue("link"), Paper: p, Err: err.Error() + "."})
		return
	}
	saved, err := u.st.PaperByCitekey(p.Citekey)
	if err != nil {
		u.fail(w, err)
		return
	}
	if r.FormValue("then") == "claim" {
		redirect(w, r, withFlash("/claims/new?paper="+url.QueryEscape(saved.Citekey), "Added "+saved.Citekey+"."))
		return
	}
	redirect(w, r, withFlash(fmt.Sprintf("/papers/%d", saved.ID), "Added "+saved.Citekey+"."))
}

// ---------- import ----------

type importData struct {
	Report *bib.Report
	File   string
	Err    string
}

func (u *UI) importPage(w http.ResponseWriter, r *http.Request) {
	u.render(w, r, "import", "import", "Import", importData{})
}

func (u *UI) importBib(w http.ResponseWriter, r *http.Request) {
	d := importData{}
	f, hdr, err := r.FormFile("bib")
	if err != nil {
		d.Err = "Choose a .bib file exported from Mendeley."
		u.render(w, r, "import", "import", "Import", d)
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		u.fail(w, err)
		return
	}
	d.File = hdr.Filename
	rep, err := bib.Import(u.st, string(b))
	if err != nil {
		d.Err = err.Error()
	}
	d.Report = &rep
	u.render(w, r, "import", "import", "Import", d)
}
