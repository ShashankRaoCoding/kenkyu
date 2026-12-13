package challenge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

const claim = "Gene regulatory network inference methods perform poorly on benchmarks."

func TestTerms(t *testing.T) {
	got := Terms(claim)
	want := []string{"regulatory", "network", "inference", "methods", "perform", "benchmarks"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Terms = %q, want %q", got, want)
	}
	if got := Terms("Insomnia follows hot flushes."); !reflect.DeepEqual(got, []string{"insomnia", "follows", "hot", "flushes"}) {
		t.Errorf("short claim kept whole: %q", got)
	}
}

func TestQuery(t *testing.T) {
	q := Query([]string{"insomnia", "flushes"}, false)
	if !strings.HasPrefix(q, "(insomnia AND flushes) AND (") || !strings.Contains(q, `"no association"[tiab]`) {
		t.Errorf("strict query = %s", q)
	}
	if q := Query([]string{"insomnia", "flushes"}, true); !strings.HasPrefix(q, "(insomnia OR flushes) AND (") {
		t.Errorf("broad query = %s", q)
	}
	if Query(nil, false) != "" {
		t.Error("no terms should give no query")
	}
}

func TestCueSpans(t *testing.T) {
	for s, want := range map[string]int{
		"We found no significant association between X and Y.": 1,
		"X was not associated with Y.":                         1,
		"These results did not replicate.":                     1,
		"This is not only a technical point.":                  0,
		"Contrary to earlier work, X failed to predict Y.":     2,
		"X strongly regulates Y.":                              0,
	} {
		if got := len(cueSpans(s)); got != want {
			t.Errorf("cueSpans(%q) found %d, want %d", s, got, want)
		}
	}
}

func TestSameWord(t *testing.T) {
	yes := [][2]string{{"regulates", "regulate"}, {"regulation", "regulate"}, {"regulatory", "regulates"}, {"networks", "network"},
		{"benchmarking", "benchmarks"}, {"genes", "gene"}, {"inference", "infer"}, {"inferred", "infer"}, {"performed", "perform"}, {"studies", "study"}}
	no := [][2]string{{"general", "gene"}, {"genome", "gene"}, {"regular", "regulatory"}, {"perform", "poorly"}, {"network", "networking-free"}}
	for _, p := range yes {
		if !sameWord(p[0], p[1]) {
			t.Errorf("sameWord(%q, %q) = false", p[0], p[1])
		}
	}
	for _, p := range no {
		if sameWord(p[0], p[1]) {
			t.Errorf("sameWord(%q, %q) = true", p[0], p[1])
		}
	}
}

func TestSentences(t *testing.T) {
	got := Sentences("Smith et al. found X in E. coli. Then Y happened! Done")
	want := []string{"Smith et al. found X in E. coli.", "Then Y happened!", "Done"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Sentences = %q", got)
	}
}

func fixture(t *testing.T) []byte {
	b, err := os.ReadFile("testdata/efetch.xml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseEFetch(t *testing.T) {
	arts, err := ParseEFetch(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 3 {
		t.Fatalf("got %d articles", len(arts))
	}
	a := arts[1]
	if a.PMID != "22222222" || a.Meta.Year != "2019" || a.Meta.DOI != "10.1000/two" || a.Meta.Venue != "Nature methods" {
		t.Errorf("article 2 = %+v", a)
	}
	if a.Meta.Title != "Network inference with in silico perturbations" {
		t.Errorf("title = %q", a.Meta.Title)
	}
	if got := a.Meta.AuthorString(); got != "Doe, J; DREAM Consortium" {
		t.Errorf("authors = %q", got)
	}
	if !strings.Contains(a.Abstract, "on E. coli benchmarks") {
		t.Errorf("inline tags not flattened: %q", a.Abstract)
	}
	if arts[0].Meta.DOI != "10.1000/one" || arts[0].Meta.AuthorString() != "Pratapa, Aditya" {
		t.Errorf("article 1 = %+v", arts[0].Meta)
	}
	if !strings.HasPrefix(arts[0].Abstract, "Many tools infer") || !strings.Contains(arts[0].Abstract, "close to random.") {
		t.Errorf("structured abstract not joined: %q", arts[0].Abstract)
	}
}

func TestRank(t *testing.T) {
	arts, _ := ParseEFetch(fixture(t))
	rs := Rank(arts, Terms(claim))
	order := []string{rs[0].PMID, rs[1].PMID, rs[2].PMID}
	if !reflect.DeepEqual(order, []string{"22222222", "11111111", "33333333"}) {
		t.Fatalf("order = %v", order)
	}
	top := rs[0]
	if !top.Cue || len(top.Matched) != 6 || top.Rank != 2 {
		t.Errorf("top = cue %v, matched %v, rank %d", top.Cue, top.Matched, top.Rank)
	}
	if !strings.HasPrefix(top.Plain, "Contrary to earlier reports") {
		t.Errorf("evidence = %q", top.Plain)
	}
	h := string(EvidenceHTML(top.Evidence))
	for _, want := range []string{`<strong class="cue">Contrary to</strong>`, `<strong class="cue">did not</strong>`, `<mark>regulatory</mark>`, `<mark>benchmarks</mark>`} {
		if !strings.Contains(h, want) {
			t.Errorf("evidence HTML lacks %s: %s", want, h)
		}
	}
	if rs[1].Cue || rs[2].Cue {
		t.Error("papers without a negative sentence naming the claim should not count as counter-evidence")
	}
}

func TestEvidenceHTMLEscapes(t *testing.T) {
	if got := EvidenceHTML("a <b> \x02c\x03"); got != "a &lt;b&gt; <mark>c</mark>" {
		t.Errorf("got %s", got)
	}
}

func TestChallenge(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/esearch.fcgi"):
			term := r.URL.Query().Get("term")
			queries = append(queries, term)
			if strings.Contains(term, " AND methods AND") { // strict: too few
				w.Write([]byte(`{"esearchresult":{"count":"1","idlist":["22222222"]}}`))
				return
			}
			w.Write([]byte(`{"esearchresult":{"count":"412","idlist":["11111111","22222222","33333333"]}}`))
		case strings.HasSuffix(r.URL.Path, "/efetch.fcgi"):
			w.Write(fixture(t))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL + "/"}

	rep, err := c.Challenge(context.Background(), claim, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 || !rep.Broad || rep.Count != 412 || len(rep.Results) != 3 {
		t.Fatalf("queries %q, report %+v", queries, rep)
	}
	if rep.Results[0].PMID != "22222222" {
		t.Errorf("top = %s", rep.Results[0].PMID)
	}
	if !strings.HasPrefix(rep.PubMedURL(), "https://pubmed.ncbi.nlm.nih.gov/?term=%28regulatory+OR") {
		t.Errorf("PubMedURL = %s", rep.PubMedURL())
	}

	// A query typed by the user runs as given, with no fallback.
	queries = nil
	if _, err := c.Challenge(context.Background(), claim, "insomnia AND methods AND x"); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 || queries[0] != "insomnia AND methods AND x" {
		t.Errorf("custom query: %q", queries)
	}
}
