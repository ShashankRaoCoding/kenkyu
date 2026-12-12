package check

import (
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kensen/store"
)

// fake returns the same hits for every search.
type fake struct {
	hits   []store.Hit
	papers map[string]bool
}

func (f fake) Search(string, int) ([]store.Hit, error) { return f.hits, nil }
func (f fake) PaperByCitekey(k string) (store.Paper, error) {
	if f.papers[k] {
		return store.Paper{Citekey: k}, nil
	}
	return store.Paper{}, store.ErrNotFound
}

func link(key, typ string) store.Link {
	return store.Link{Type: typ, Paper: store.Paper{Citekey: key}}
}

func hit(id int64, text, highlight string, links ...store.Link) store.Hit {
	return store.Hit{Claim: store.Claim{ID: id, Text: text}, Highlight: highlight, Links: links}
}

const claimText = "GRN inference methods perform poorly on real data."
const hl = "\x02GRN\x03 \x02inference\x03 methods perform \x02poorly\x03 on real data."

func kinds(ds []Diagnostic) string {
	var k []string
	for _, d := range ds {
		k = append(k, d.Severity+":"+d.Kind)
	}
	return strings.Join(k, ",")
}

func run(t *testing.T, lib Library, text string, keys ...string) []Diagnostic {
	t.Helper()
	ds, err := Check(lib, Sentence{Text: text, Keys: keys})
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestCheck(t *testing.T) {
	partial := fake{hits: []store.Hit{hit(1, claimText, hl, link("Pratapa2020", "partially supports"), link("Chen2018", "supports"))}}
	contested := fake{hits: []store.Hit{hit(1, claimText, hl, link("Pratapa2020", "supports"), link("Doe2019", "contradicts"))}}
	single := fake{hits: []store.Hit{hit(1, claimText, hl, link("Pratapa2020", "supports"))}}

	cases := []struct {
		name string
		lib  Library
		text string
		keys []string
		want string
	}{
		{"fine", partial, "GRN inference performs poorly on real data [@Chen2018].", []string{"Chen2018"}, ""},
		{"overstated", partial, "This demonstrates that GRN inference performs poorly [@Pratapa2020].", []string{"Pratapa2020"}, "warning:overstated"},
		{"hedged is fine", partial, "This suggests GRN inference performs poorly [@Pratapa2020].", []string{"Pratapa2020"}, ""},
		{"strong but one full supporter", partial, "GRN inference clearly performs poorly [@Pratapa2020; @Chen2018].", []string{"Pratapa2020", "Chen2018"}, ""},
		{"single source", single, "Benchmarks prove GRN inference performs poorly [@Pratapa2020].", []string{"Pratapa2020"}, "warning:single-source"},
		{"cites a contradicting paper", contested, "GRN inference performs poorly [@Doe2019].", []string{"Doe2019"}, "error:contradicts"},
		{"contradicting paper, acknowledged", contested, "However, GRN inference did well in one study [@Doe2019].", []string{"Doe2019"}, ""},
		{"contested, not acknowledged", contested, "GRN inference performs poorly [@Pratapa2020].", []string{"Pratapa2020"}, "warning:contested"},
		{"contested, acknowledged", contested, "Although debated, GRN inference performs poorly [@Pratapa2020].", []string{"Pratapa2020"}, ""},
		{"contested, both cited", contested, "GRN inference performs poorly [@Pratapa2020; @Doe2019].", []string{"Pratapa2020", "Doe2019"}, "error:contradicts"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ds := run(t, c.lib, c.text, c.keys...)
			if got := kinds(ds); got != c.want {
				t.Errorf("got %q, want %q: %+v", got, c.want, ds)
			}
			for _, d := range ds {
				if d.ClaimID != 1 || d.Message == "" {
					t.Errorf("diagnostic lacks claim or message: %+v", d)
				}
			}
		})
	}
}

func TestCheckDetails(t *testing.T) {
	partial := fake{hits: []store.Hit{hit(1, claimText, hl, link("Pratapa2020", "partially supports"))}}
	ds := run(t, partial, "This demonstrates that GRN inference performs poorly [@Pratapa2020].", "Pratapa2020")
	if len(ds) != 1 || ds[0].Word != "demonstrates" || !strings.Contains(ds[0].Message, "@Pratapa2020 only partially supports “GRN inference methods perform poorly on real data”") {
		t.Errorf("got %+v", ds)
	}
	contested := fake{hits: []store.Hit{hit(1, claimText, hl, link("Doe2019", "contradicts"))}}
	ds = run(t, contested, "GRN inference performs poorly [@Doe2019].", "Doe2019")
	if len(ds) != 1 || ds[0].Key != "Doe2019" {
		t.Errorf("contradicts should underline the key: %+v", ds)
	}
}

func TestUnmatched(t *testing.T) {
	// The only hit shares one word with the sentence: not the claim it makes.
	weak := fake{
		hits:   []store.Hit{hit(2, "Sleep improves memory.", "\x02Sleep\x03 improves memory.", link("Pratapa2020", "supports"))},
		papers: map[string]bool{"Pratapa2020": true},
	}
	ds := run(t, weak, "Poor sleep tracks with GRN inference results [@Pratapa2020; @Missing2000].", "Pratapa2020", "Missing2000")
	if kinds(ds) != "info:unmatched" || ds[0].Key != "Pratapa2020" {
		t.Errorf("got %+v", ds)
	}
	if ds := run(t, weak, "No citation here."); ds != nil {
		t.Errorf("uncited sentence: %+v", ds)
	}
}
