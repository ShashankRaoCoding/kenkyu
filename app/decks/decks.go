// Package decks is what kenrei does with presentations. The browser draws
// and animates them (ui/static/deck); this package keeps the scene, formats
// citations, keeps each slide's picture for thumbnails and PDF, and builds a
// first deck from a draft.
package decks

import (
	"encoding/json"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/papers"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/cite"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// List returns every deck with its scene, and the titles of the drafts they
// are linked to, by document id.
func List(st *store.Store) ([]store.Deck, map[int64]string, error) {
	ds, err := st.Decks()
	if err != nil {
		return nil, nil, err
	}
	drafts := map[int64]string{}
	for i, d := range ds {
		// Decks leaves scenes out (the sidebar only needs titles); the list
		// page counts slides and shows the first one, so read each whole.
		if full, err := st.DeckByID(d.ID); err == nil {
			ds[i] = full
		}
		if title := draftTitle(st, d); title != "" {
			drafts[d.DocumentID] = title
		}
	}
	return ds, drafts, nil
}

// draftTitle is the title of the draft a deck is linked to, or "".
func draftTitle(st *store.Store, d store.Deck) string {
	if d.DocumentID == 0 {
		return ""
	}
	doc, err := st.DocumentByID(d.DocumentID)
	if err != nil {
		return ""
	}
	return doc.Title
}

// Create starts a deck. Given a document id it is built from that draft: a
// title slide, then one slide per heading, under the draft's title unless
// one is given. documentID 0 starts an empty deck.
func Create(st *store.Store, title string, documentID int64) (int64, error) {
	if documentID == 0 {
		return st.CreateDeck(title, "", 0)
	}
	doc, err := st.DocumentByID(documentID)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(title) == "" {
		title = doc.Title
	}
	scene, err := json.Marshal(sceneFromDraft(doc.Title, doc.Body))
	if err != nil {
		return 0, err
	}
	return st.CreateDeck(title, string(scene), documentID)
}

// Import makes a deck from a ryusei scene.json (or a deck's own scene). The
// editor upgrades older scenes when it opens them.
func Import(st *store.Store, filename string, scene []byte) (int64, error) {
	if err := validScene(scene); err != nil {
		return 0, problem.New(problem.Invalid, "%s: %v", filename, err)
	}
	title := strings.TrimSuffix(filename, ".json")
	if title == "scene" || title == "" {
		title = "Imported deck"
	}
	return st.CreateDeck(title, string(scene), 0)
}

// SetStyle sets the reference style a deck's citations are written in.
func SetStyle(st *store.Store, id int64, style string) error {
	s, ok := cite.Lookup(style)
	if !ok {
		return problem.New(problem.Invalid, "unknown reference style")
	}
	return st.SetDeckStyle(id, s.Key)
}

// Styles lists the reference styles to choose from.
func Styles() []cite.StyleInfo {
	var out []cite.StyleInfo
	for _, s := range cite.Styles() {
		out = append(out, s.Info())
	}
	return out
}

const maxCitations = 20000

// Cite formats citation groups, such as "@Doe2019; @Smith2020", in a style.
func Cite(st *store.Store, style string, groups []string) (cite.Rendered, error) {
	if len(groups) > maxCitations {
		return cite.Rendered{}, problem.New(problem.TooLarge, "too many citations")
	}
	refs, err := papers.Refs(st)
	if err != nil {
		return cite.Rendered{}, err
	}
	byKey := make(map[string]cite.Ref, len(refs))
	for _, r := range refs {
		byKey[r.Key] = r
	}
	s, _ := cite.Lookup(style)
	return s.RenderGroups(groups, byKey), nil
}

// Draft is the linked draft's material for the deck editor's Draft panel.
// It is nil when the deck has no draft.
func Draft(st *store.Store, d store.Deck) (*store.Document, []Section, error) {
	if d.DocumentID == 0 {
		return nil, []Section{}, nil
	}
	doc, err := st.DocumentByID(d.DocumentID)
	if err != nil {
		return nil, nil, err
	}
	return &doc, Sections(doc.Body), nil
}
