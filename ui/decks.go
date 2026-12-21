package ui

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/decks"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/cite"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// deckHandlers serves presentations. The browser draws and animates
// everything (static/deck/).
type deckHandlers struct{ *view }

func (h deckHandlers) routes(s *server.Server) {
	h.handle(s, "GET /decks", h.list)
	h.handle(s, "POST /decks", h.create)
	h.handle(s, "POST /decks/import", h.importScene)
	h.handle(s, "GET /decks/{id}", withID(h.page))
	h.handle(s, "GET /decks/{id}/present", withID(h.present))
	h.handle(s, "POST /decks/{id}/scene", withID(h.saveScene))
	h.handle(s, "POST /decks/{id}/rename", withID(h.rename))
	h.handle(s, "POST /decks/{id}/style", withID(h.setStyle))
	h.handle(s, "POST /decks/{id}/delete", withID(h.delete))
	h.handle(s, "GET /decks/{id}/frames", withID(h.frameHashes))
	h.handle(s, "POST /decks/{id}/frames", withID(h.saveFrames))
	h.handle(s, "GET /decks/{id}/draft", withID(h.draft))
	h.handle(s, "GET /decks/{id}/export.pdf", withID(h.pdf))
	h.handle(s, "GET /deck/{id}/{file}", withID(h.picture))
	h.handle(s, "POST /api/cite", h.cite)
}

func deckURL(id int64) string { return fmt.Sprintf("/decks/%d", id) }

type decksData struct {
	Decks []store.Deck
	Docs  map[int64]string // linked draft titles
}

func (h deckHandlers) list(w http.ResponseWriter, r *http.Request) error {
	ds, drafts, err := decks.List(h.st)
	if err != nil {
		return err
	}
	return h.render(w, r, "decks", "decks", "Decks", decksData{Decks: ds, Docs: drafts})
}

// create starts a deck: an empty one, or with from=<document id> one built
// from that draft.
func (h deckHandlers) create(w http.ResponseWriter, r *http.Request) error {
	var draft int64
	if from := r.FormValue("from"); from != "" {
		if _, err := fmt.Sscan(from, &draft); err != nil {
			return problem.New(problem.Invalid, "from must be a document id")
		}
	}
	id, err := decks.Create(h.st, r.FormValue("title"), draft)
	if err != nil {
		return err
	}
	return redirect(w, r, deckURL(id))
}

func (h deckHandlers) importScene(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, decks.MaxSceneBytes+1<<20)
	name, data, err := readFile(r, "scene", decks.MaxSceneBytes+1)
	if errors.Is(err, errNoFile) {
		return problem.New(problem.Invalid, "choose a scene.json file to import")
	}
	if err != nil {
		return err
	}
	id, err := decks.Import(h.st, name, data)
	if err != nil {
		return err
	}
	return redirect(w, r, deckURL(id))
}

type deckData struct {
	Deck   store.Deck
	Styles []cite.StyleInfo
	Doc    string // title of the linked draft
	JSON   string // what the editor starts from
}

func (h deckHandlers) open(id int64) (deckData, error) {
	d, err := h.st.DeckByID(id)
	if err != nil {
		return deckData{}, err
	}
	boot, draft := decks.Boot(h.st, d)
	return deckData{Deck: d, Styles: decks.Styles(), Doc: draft, JSON: boot}, nil
}

func (h deckHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := h.open(id)
	if err != nil {
		return err
	}
	return h.render(w, r, "deck", "deck", d.Deck.Title, d)
}

// present shows the deck full screen, with nothing else on the page.
func (h deckHandlers) present(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := h.open(id)
	if err != nil {
		return err
	}
	return h.exec(w, "present", "present", d)
}

func (h deckHandlers) saveScene(w http.ResponseWriter, r *http.Request, id int64) error {
	scene, err := io.ReadAll(io.LimitReader(r.Body, decks.MaxSceneBytes+1))
	if err != nil {
		return err
	}
	if err := decks.SaveScene(h.st, id, scene); err != nil {
		return err
	}
	return noContent(w)
}

func (h deckHandlers) rename(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.RenameDeck(id, r.FormValue("title")); err != nil {
		return err
	}
	return noContent(w)
}

func (h deckHandlers) setStyle(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := decks.SetStyle(h.st, id, r.FormValue("style")); err != nil {
		return err
	}
	return noContent(w)
}

func (h deckHandlers) delete(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.DeleteDeck(id); err != nil {
		return err
	}
	return redirectWith(w, r, "/decks", "Deck deleted")
}

func (h deckHandlers) frameHashes(w http.ResponseWriter, r *http.Request, id int64) error {
	hashes, err := h.st.DeckFrameHashes(id)
	if err != nil {
		return err
	}
	return writeJSON(w, hashes)
}

// saveFrames takes the pictures the editor drew:
// {"slides": ["s1", "s2"], "frames": [{"slide": "s2", "hash": "…", "png": "data:image/png;base64,…"}]}
func (h deckHandlers) saveFrames(w http.ResponseWriter, r *http.Request, id int64) error {
	var req struct {
		Slides []string      `json:"slides"`
		Frames []decks.Frame `json:"frames"`
	}
	if err := readJSON(r, 200<<20, &req); err != nil {
		return err
	}
	if err := decks.SaveFrames(h.st, id, req.Slides, req.Frames); err != nil {
		return err
	}
	return noContent(w)
}

// picture serves /deck/{id}/{slide}.png, a slide's final look.
func (h deckHandlers) picture(w http.ResponseWriter, r *http.Request, id int64) error {
	slide, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	if !ok {
		http.NotFound(w, r)
		return nil
	}
	f, err := decks.Picture(h.st, id, slide)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	if notModified(w, r, `"`+f.Hash+`"`) {
		return nil
	}
	w.Write(f.PNG)
	return nil
}

func (h deckHandlers) pdf(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := h.st.DeckByID(id)
	if err != nil {
		return err
	}
	data, err := decks.PDF(h.st, d)
	if err != nil {
		return err
	}
	return download(w, pdfType, decks.FileName(d.Title)+".pdf", data)
}

func (h deckHandlers) draft(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := h.st.DeckByID(id)
	if err != nil {
		return err
	}
	doc, sections, err := decks.Draft(h.st, d)
	if err != nil {
		return err
	}
	out := map[string]any{"sections": sections}
	if doc != nil {
		out["id"], out["title"] = doc.ID, doc.Title
	}
	return writeJSON(w, out)
}

// cite formats citation groups for a page that lays out its own text:
// {"style": "vancouver", "groups": ["@Smith2020", "@Doe2019; @Smith2020"]}
func (h deckHandlers) cite(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Style  string   `json:"style"`
		Groups []string `json:"groups"`
	}
	if err := readJSON(r, 4<<20, &req); err != nil {
		return err
	}
	rendered, err := decks.Cite(h.st, req.Style, req.Groups)
	if err != nil {
		return err
	}
	return writeJSON(w, rendered)
}
