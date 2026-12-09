package store

import (
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func mustPaper(t *testing.T, st *Store, key, title string) Paper {
	t.Helper()
	if _, err := st.UpsertPaper(Paper{Citekey: key, Title: title, Authors: "Doe, J.", Year: "2020"}); err != nil {
		t.Fatal(err)
	}
	p, err := st.PaperByCitekey(key)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestManyToManyAndSearch(t *testing.T) {
	st := open(t)
	a := mustPaper(t, st, "A2020", "Paper A")
	b := mustPaper(t, st, "B2021", "Paper B")

	c1, _ := st.CreateClaim(Claim{Text: "Gene regulatory networks improve drug response prediction", Tags: "GRN, prediction"})
	c2, _ := st.CreateClaim(Claim{Text: "Benchmarks of network inference use curated gold standards", Tags: "benchmarking"})
	for _, l := range []Link{
		{ClaimID: c1, PaperID: a.ID, Type: "supports", Page: "4"},
		{ClaimID: c1, PaperID: b.ID, Type: "contradicts"},
		{ClaimID: c2, PaperID: a.ID, Type: "partially supports"},
	} {
		if err := st.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}
	// re-linking the same pair updates rather than duplicates
	if err := st.AddLink(Link{ClaimID: c1, PaperID: b.ID, Type: "partially supports"}); err != nil {
		t.Fatal(err)
	}

	hits, err := st.Search(`"regulatory" OR "networks" OR "predict"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].Claim.ID != c1 {
		t.Fatalf("want claim %d first, got %+v", c1, hits)
	}
	if len(hits[0].Links) != 2 || hits[0].Links[0].Paper.Citekey != "A2020" || hits[0].Links[1].Type != "partially supports" {
		t.Errorf("links = %+v", hits[0].Links)
	}
	if hits[0].Highlight == hits[0].Claim.Text {
		t.Errorf("no highlight markers in %q", hits[0].Highlight)
	}

	// porter stemming: "predict" matched "prediction"; tags are searchable
	if hits, _ := st.Search(`"benchmarking"`, 10); len(hits) != 1 || hits[0].Claim.ID != c2 {
		t.Errorf("tag search = %+v", hits)
	}

	byPaper, _ := st.LinksForPaper(a.ID)
	if len(byPaper) != 2 || byPaper[0].Type != "supports" {
		t.Errorf("paper view = %+v", byPaper)
	}

	tagged, _ := st.Claims("grn", 0)
	if len(tagged) != 1 || tagged[0].ID != c1 || tagged[0].PaperCount != 2 {
		t.Errorf("tag filter = %+v", tagged)
	}

	// updating a claim re-indexes it
	if err := st.UpdateClaim(Claim{ID: c2, Text: "Gold standards are incomplete"}); err != nil {
		t.Fatal(err)
	}
	if hits, _ := st.Search(`"curated"`, 10); len(hits) != 0 {
		t.Errorf("stale index: %+v", hits)
	}

	// deleting a claim removes its links, not its papers
	if err := st.DeleteClaim(c1); err != nil {
		t.Fatal(err)
	}
	p, c, l, _ := st.Counts()
	if p != 2 || c != 1 || l != 1 {
		t.Errorf("counts after delete = %d %d %d", p, c, l)
	}
	if hits, _ := st.Search(`"regulatory"`, 10); len(hits) != 0 {
		t.Errorf("deleted claim still found: %+v", hits)
	}
}

func TestUpsertPaper(t *testing.T) {
	st := open(t)
	created, _ := st.UpsertPaper(Paper{Citekey: "K", Title: "old"})
	again, _ := st.UpsertPaper(Paper{Citekey: "K", Title: "new"})
	p, _ := st.PaperByCitekey("K")
	if !created || again || p.Title != "new" {
		t.Errorf("created=%v again=%v title=%q", created, again, p.Title)
	}
	if err := st.AddLink(Link{ClaimID: 1, PaperID: p.ID, Type: "maybe"}); err == nil {
		t.Error("bad link type accepted")
	}
}
