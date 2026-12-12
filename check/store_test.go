package check

import (
	"path/filepath"
	"testing"

	"github.com/ShashankRaoCoding/kensen/store"
)

// The same checks against a real library: FTS5 ranking, Porter stemming and
// highlight() decide which claim a sentence makes.
func TestCheckWithStore(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	paper := func(key string) store.Paper {
		if _, err := st.UpsertPaper(store.Paper{Citekey: key, Title: "Paper " + key, Authors: "Doe, J.", Year: "2020"}); err != nil {
			t.Fatal(err)
		}
		p, _ := st.PaperByCitekey(key)
		return p
	}
	pr, doe, other := paper("Pratapa2020"), paper("Doe2019"), paper("Other2010")
	grn, _ := st.CreateClaim(store.Claim{Text: "Gene regulatory network inference methods perform poorly on real data"})
	sleep, _ := st.CreateClaim(store.Claim{Text: "Sleep deprivation impairs memory consolidation"})
	for _, l := range []store.Link{
		{ClaimID: grn, PaperID: pr.ID, Type: "partially supports"},
		{ClaimID: grn, PaperID: doe.ID, Type: "contradicts"},
		{ClaimID: sleep, PaperID: other.ID, Type: "supports"},
	} {
		if err := st.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}

	ds, err := Check(st, Sentence{Text: "This demonstrates that regulatory network inference performs poorly on real data [@Pratapa2020].", Keys: []string{"Pratapa2020"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(ds); got != "warning:overstated,warning:contested" || ds[0].ClaimID != grn || ds[0].Word != "demonstrates" {
		t.Errorf("got %q: %+v", got, ds)
	}

	ds, _ = Check(st, Sentence{Text: "Regulatory network inference performs poorly [@Doe2019].", Keys: []string{"Doe2019"}})
	if kinds(ds) != "error:contradicts" {
		t.Errorf("citing the contradicting paper: %+v", ds)
	}

	ds, _ = Check(st, Sentence{Text: "Memory improves with network inference [@Other2010; @Missing1999].", Keys: []string{"Other2010", "Missing1999"}})
	if kinds(ds) != "info:unmatched" || ds[0].Key != "Other2010" {
		t.Errorf("unrelated citation: %+v", ds)
	}
}
