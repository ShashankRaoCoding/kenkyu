package count

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenkyu/pubmed"
)

var arts = []pubmed.Article{
	{PMID: "1", Title: "An RNAi screen", Abstract: "We ran a genetic screen with RNAi lines."},
	{PMID: "2", Title: "CRISPR knockouts", Abstract: "Cas9 mutants were screened."},
	{PMID: "3", Title: "A review of RNAi"},                              // no abstract
	{PMID: "4", Title: "Muscle", Abstract: "Loss-of-function alleles."}, // matches nothing
}

func TestTally(t *testing.T) {
	kws, res, err := Compile([]string{"RNAi", "screen*", "RNAi", " "})
	if err != nil {
		t.Fatal(err)
	}
	if len(kws) != 2 {
		t.Fatalf("repeats and blanks should be dropped: %q", kws)
	}
	r := Tally(kws, res, arts, false)
	if r.Searched != 3 || len(r.Papers) != 4 || r.Papers[2].Searched {
		t.Fatalf("searched %d of %d", r.Searched, len(r.Papers))
	}
	got := []string{}
	for _, row := range r.Rows {
		got = append(got, fmt.Sprintf("%s %s %.1f", row.Keyword, row.Ratio(), row.Percent))
	}
	want := "RNAi 1/3 33.3|screen* 2/3 66.7|ANY keyword 2/3 66.7|ALL keywords 1/3 33.3"
	if strings.Join(got, "|") != want {
		t.Errorf("rows\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}

	// Titles count when asked, which also brings in the paper with no abstract.
	r = Tally(kws, res, arts, true)
	if r.Searched != 4 || r.Rows[0].Papers != 2 {
		t.Errorf("with titles: searched %d, RNAi %d", r.Searched, r.Rows[0].Papers)
	}
}

func TestCompileErrors(t *testing.T) {
	if _, _, err := Compile(nil); err == nil {
		t.Error("no keywords should be an error")
	}
	if _, _, err := Compile([]string{"re:(?<!x)y"}); err == nil || !strings.Contains(err.Error(), "re:(?<!x)y") {
		t.Errorf("bad regexp error should name the keyword: %v", err)
	}
}

func TestRunAndOutputs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch {
		case strings.HasSuffix(r.URL.Path, "/esearch.fcgi"):
			fmt.Fprint(w, `{"esearchresult":{"count":"2","idlist":["10","11"]}}`)
		case strings.HasSuffix(r.URL.Path, "/efetch.fcgi"):
			fmt.Fprint(w, `<PubmedArticleSet>`+
				`<PubmedArticle><MedlineCitation><PMID>10</PMID><Article><ArticleTitle>A</ArticleTitle><Abstract><AbstractText>RNAi, "quoted"</AbstractText></Abstract></Article></MedlineCitation></PubmedArticle>`+
				`<PubmedArticle><MedlineCitation><PMID>11</PMID><Article><ArticleTitle>B</ArticleTitle><Abstract><AbstractText>Nothing here</AbstractText></Abstract></Article></MedlineCitation></PubmedArticle>`+
				`</PubmedArticleSet>`)
		}
	}))
	defer srv.Close()
	var logged []string
	r, err := Run(context.Background(), &pubmed.Client{Base: srv.URL + "/"},
		Options{Query: "drosophila", Keywords: []string{"RNAi"}},
		func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	if err != nil {
		t.Fatal(err)
	}
	if r.Found != 2 || r.Searched != 2 || len(r.Rows) != 1 || r.Rows[0].Ratio() != "1/2" || r.Rows[0].Percent != 50 {
		t.Fatalf("result %+v", r)
	}
	if !strings.Contains(strings.Join(logged, "\n"), "read 2/2") {
		t.Errorf("progress not logged: %q", logged)
	}

	var sum, pap, rep bytes.Buffer
	WriteSummary(&sum, r)
	WritePapers(&pap, r)
	Report(&rep, r)
	if sum.String() != "keyword,papers,total,ratio,percent\nRNAi,1,2,1/2,50.0\n" {
		t.Errorf("summary CSV:\n%s", sum.String())
	}
	if !strings.HasPrefix(pap.String(), "pmid,year,title,journal,doi,searched,RNAi,abstract\n10,,A,,,yes,yes,\"RNAi, \"\"quoted\"\"\"\n11,") {
		t.Errorf("papers CSV:\n%s", pap.String())
	}
	if !strings.Contains(rep.String(), "RNAi") || !strings.Contains(rep.String(), "50.0%") {
		t.Errorf("report:\n%s", rep.String())
	}

	if _, err := Run(context.Background(), &pubmed.Client{Base: srv.URL + "/"}, Options{Keywords: []string{"x"}}, nil); err == nil {
		t.Error("an empty query should be an error")
	}
}
