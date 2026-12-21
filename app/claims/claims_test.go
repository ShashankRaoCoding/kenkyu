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
		"no text":       {"", Evidence{Type: "supports"}},
		"bad type":      {"X", Evidence{Type: "proves"}},
		"unknown paper": {"X", Evidence{Paper: "Nope", Type: "supports"}},
	} {
		if _, err := Create(st, c.text, "", c.ev); problem.KindOf(err) != problem.Invalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	if cs, _ := st.Claims("", 0); len(cs) != 0 {
		t.Fatalf("a refused claim was saved: %+v", cs)
	}

	id, err := Create(st, "X regulates Y", "GRN, b", Evidence{Paper: "Smith2020", Type: "contradicts", Page: "4"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(st, id)
	if err != nil || d.Claim.Tags != "grn, b" || len(d.Links) != 1 || d.Links[0].Type != "contradicts" || d.Links[0].Page != "4" {
		t.Errorf("saved: %+v %v", d, err)
	}
}

func TestAddEvidenceDefaultsToSupports(t *testing.T) {
	st := testlib.Open(t, store.Paper{Citekey: "Smith2020", Title: "Networks"})
	id, _ := st.CreateClaim(store.Claim{Text: "X"})
	ev, err := AddEvidence(st, id, Evidence{Paper: "Smith2020"})
	if err != nil || ev.Type != "supports" {
		t.Errorf("%+v %v", ev, err)
	}
	if _, err := AddEvidence(st, id, Evidence{Paper: "Nope"}); problem.KindOf(err) != problem.Invalid {
		t.Errorf("unknown paper: %v", err)
	}
}
