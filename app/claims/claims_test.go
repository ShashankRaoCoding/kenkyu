package claims

import (
	"testing"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/internal/testlib"
	"github.com/ShashankRaoCoding/kenrei/store"
)

func TestCreate(t *testing.T) {
	st := testlib.Open(t, store.Paper{Citekey: "Smith2020", Title: "Networks"})
	for name, c := range map[string]struct {
		text string
		ev   Evidence
	}{
		"no text":       {"", Evidence{}},
		"unknown paper": {"X", Evidence{Paper: "Nope"}},
	} {
		if _, err := Create(st, c.text, "", c.ev); problem.KindOf(err) != problem.Invalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	if cs, _ := st.Claims("", 0); len(cs) != 0 {
		t.Fatalf("a refused claim was saved: %+v", cs)
	}

	id, err := Create(st, "X regulates Y", "GRN, b", Evidence{Paper: "Smith2020", Page: "4"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(st, id)
	if err != nil || d.Claim.Tags != "grn, b" || len(d.Links) != 1 || d.Links[0].Type != "supports" || d.Links[0].Page != "4" {
		t.Errorf("saved: %+v %v", d, err)
	}
}

func TestAddEvidence(t *testing.T) {
	st := testlib.Open(t, store.Paper{Citekey: "Smith2020"}, store.Paper{Citekey: "Doe2019"})
	id, _ := st.CreateClaim(store.Claim{Text: "X"})
	doe, _ := st.PaperByCitekey("Doe2019")
	if err := st.AddLink(store.Link{ClaimID: id, PaperID: doe.ID, Type: "contradicts"}); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"Smith2020": "supports",
		"Doe2019":   "contradicts", // linking again does not turn it round
	} {
		if _, err := AddEvidence(st, id, Evidence{Paper: key, Page: "7"}); err != nil {
			t.Fatal(err)
		}
		links, _ := st.LinksForClaims(id)
		for _, l := range links[id] {
			if l.Paper.Citekey == key && (l.Type != want || l.Page != "7") {
				t.Errorf("%s: %+v", key, l)
			}
		}
	}
	if _, err := AddEvidence(st, id, Evidence{Paper: "Nope"}); problem.KindOf(err) != problem.Invalid {
		t.Errorf("unknown paper: %v", err)
	}
}
