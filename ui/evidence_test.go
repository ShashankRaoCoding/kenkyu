package ui

import (
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/app/evidence"
	"github.com/ShashankRaoCoding/kenrei/challenge"
	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// The templates parse when kenrei starts; this renders the new partials so
// a mistake in them fails here rather than in the browser.
func TestChallengeTemplates(t *testing.T) {
	u, err := New(nil, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	res := challenge.Result{
		Article: challenge.Article{PMID: "22222222", Meta: lookup.Meta{
			Title: "Network inference <revisited>", Year: "2019", Venue: "Nature methods",
			Authors: []lookup.Author{{Family: "Doe", Given: "J"}, {Family: "Roe", Given: "A"}},
		}},
		Cue: true, Matched: []string{"regulate"}, Plain: "X did not regulate Y.", Evidence: "X \x04did not\x05 \x02regulate\x03 Y.",
	}
	d := evidence.Against{
		Claim:  store.Claim{ID: 7, Text: "X regulates Y."},
		Report: challenge.Report{Query: `(x AND regulates) AND ("no association"[tiab])`, Count: 41, Results: []challenge.Result{res}},
		Rows: []evidence.Row{
			{Result: res},
			{Result: res, Existing: &store.Paper{ID: 3, Citekey: "Doe2019"}, LinkedAs: "supports"},
		},
	}
	w := httptest.NewRecorder()
	u.exec(w, "challenge", "challenge_results", d)
	out := w.Body.String()
	for _, want := range []string{
		`<strong class="cue">did not</strong>`, `<mark>regulate</mark>`,
		`hx-post="/claims/7/challenge/link"`, `name="pmid" value="22222222"`,
		`Network inference &lt;revisited&gt;`, `Doe et al. (2019)`, `41 results in PubMed`,
		`Add and link`, `Change link`, `<option value="contradicts" selected>`,
		`hx-swap-oob="true"`, `pubmed.ncbi.nlm.nih.gov/?term=`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("results lack %q", want)
		}
	}

	w = httptest.NewRecorder()
	u.exec(w, "challenge", "challenge_linked", evidence.Linked{Paper: store.Paper{ID: 3, Citekey: "Doe2019"}, Type: "contradicts", Added: true})
	if out := w.Body.String(); !strings.Contains(out, "Added to the library as") || !strings.Contains(out, `badge contradicts`) {
		t.Errorf("linked = %s", out)
	}
}
