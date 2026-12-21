// Package switcher lists what the quick switcher (Ctrl+K) can jump to.
package switcher

import (
	"fmt"

	"github.com/ShashankRaoCoding/kenrei/store"
)

// Item is one place to jump to.
type Item struct {
	Kind  string `json:"kind"` // doc, deck, paper, claim
	URL   string `json:"url"`
	Title string `json:"title"`
	Sub   string `json:"sub,omitempty"`
}

// Items lists every document, deck, paper and claim, in that order. The page
// filters them as you type.
func Items(st *store.Store) ([]Item, error) {
	out := []Item{}
	for _, list := range []func(*store.Store) ([]Item, error){documents, decks, papers, claims} {
		items, err := list(st)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func documents(st *store.Store) (out []Item, err error) {
	docs, err := st.Documents()
	for _, d := range docs {
		out = append(out, Item{Kind: "doc", URL: fmt.Sprintf("/write/%d", d.ID), Title: d.Title})
	}
	return out, err
}

func decks(st *store.Store) (out []Item, err error) {
	ds, err := st.Decks()
	for _, d := range ds {
		out = append(out, Item{Kind: "deck", URL: fmt.Sprintf("/decks/%d", d.ID), Title: d.Title, Sub: "deck"})
	}
	return out, err
}

func papers(st *store.Store) (out []Item, err error) {
	ps, err := st.Papers("", 0)
	for _, p := range ps {
		sub := p.Citekey
		if p.Year != "" {
			sub += " · " + p.Year
		}
		out = append(out, Item{Kind: "paper", URL: fmt.Sprintf("/papers/%d", p.ID), Title: p.Title, Sub: sub})
	}
	return out, err
}

func claims(st *store.Store) (out []Item, err error) {
	cs, err := st.Claims("", 0)
	for _, c := range cs {
		out = append(out, Item{Kind: "claim", URL: fmt.Sprintf("/claims/%d", c.ID), Title: c.Text})
	}
	return out, err
}
