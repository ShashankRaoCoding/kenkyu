package store

import (
	"errors"
	"testing"
)

func TestDecks(t *testing.T) {
	st := open(t)
	doc, err := st.CreateDocument("Chapter 2")
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateDeck(" ", "", doc)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.DeckByID(id)
	if err != nil || d.Title != "Untitled deck" || d.Style != "apa" || d.DocumentID != doc {
		t.Fatalf("new: %+v %v", d, err)
	}
	scene := `{"version":2,"slides":[{"id":"s1","objects":[{"id":"f","type":"figure","src":"/fig/3@2/7.png"}]}]}`
	if err := st.SaveDeckScene(id, scene); err != nil {
		t.Fatal(err)
	}
	if err := st.RenameDeck(id, "Lab talk"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDeckStyle(id, "vancouver"); err != nil {
		t.Fatal(err)
	}
	d, _ = st.DeckByID(id)
	if d.Scene != scene || d.Title != "Lab talk" || d.Style != "vancouver" {
		t.Errorf("saved: %+v", d)
	}
	if list, _ := st.Decks(); len(list) != 1 || list[0].Scene != "" {
		t.Errorf("list: %+v", list)
	}
	if got, _ := st.DecksUsingFlow(3); len(got) != 1 {
		t.Errorf("using flow 3: %+v", got)
	}
	if got, _ := st.DecksUsingFlow(32); len(got) != 0 {
		t.Errorf("flow 32 matched flow 3: %+v", got)
	}
	if got, _ := st.DecksForDocument(doc); len(got) != 1 {
		t.Errorf("for document: %+v", got)
	}
	if err := st.SaveDeckScene(999, "{}"); !errors.Is(err, ErrNotFound) {
		t.Errorf("save missing: %v", err)
	}

	// Frames: replace, list hashes, drop slides that are gone.
	for _, f := range []DeckFrame{{id, "s1", "a", []byte{1}}, {id, "s2", "b", []byte{2}}, {id, "s1", "c", []byte{3}}} {
		if err := st.SaveDeckFrame(f); err != nil {
			t.Fatal(err)
		}
	}
	if h, _ := st.DeckFrameHashes(id); h["s1"] != "c" || h["s2"] != "b" {
		t.Errorf("hashes: %v", h)
	}
	if err := st.KeepDeckFrames(id, []string{"s1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeckFrame(id, "s2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("s2 kept: %v", err)
	}
	if f, err := st.DeckFrame(id, "s1"); err != nil || f.PNG[0] != 3 {
		t.Errorf("s1: %+v %v", f, err)
	}

	// Deleting the draft keeps the deck, unlinked; deleting the deck drops its frames.
	if err := st.DeleteDocument(doc); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.DeckByID(id); d.DocumentID != 0 {
		t.Errorf("still linked: %+v", d)
	}
	if err := st.DeleteDeck(id); err != nil {
		t.Fatal(err)
	}
	if h, _ := st.DeckFrameHashes(id); len(h) != 0 {
		t.Errorf("frames left: %v", h)
	}
}
