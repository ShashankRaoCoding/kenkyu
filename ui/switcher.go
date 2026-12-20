package ui

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// switcherJSON lists everything the quick switcher (Ctrl+K) can jump to:
// documents, papers and claims. The page filters it as you type.
func (u *UI) switcherJSON(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Kind  string `json:"kind"` // doc, deck, paper, claim
		URL   string `json:"url"`
		Title string `json:"title"`
		Sub   string `json:"sub,omitempty"`
	}
	out := []item{}
	docs, err := u.st.Documents()
	if err != nil {
		u.fail(w, err)
		return
	}
	for _, d := range docs {
		out = append(out, item{Kind: "doc", URL: "/write/" + itoa(d.ID), Title: d.Title})
	}
	decks, err := u.st.Decks()
	if err != nil {
		u.fail(w, err)
		return
	}
	for _, d := range decks {
		out = append(out, item{Kind: "deck", URL: "/decks/" + itoa(d.ID), Title: d.Title, Sub: "deck"})
	}
	papers, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	for _, p := range papers {
		sub := p.Citekey
		if p.Year != "" {
			sub += " · " + p.Year
		}
		out = append(out, item{Kind: "paper", URL: "/papers/" + itoa(p.ID), Title: p.Title, Sub: sub})
	}
	claims, err := u.st.Claims("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	for _, c := range claims {
		out = append(out, item{Kind: "claim", URL: "/claims/" + itoa(c.ID), Title: c.Text})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
