package ui

import (
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenkyu/count"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

func TestCountTemplates(t *testing.T) {
	u, err := New(nil, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	render := func(name string, data any) string {
		t.Helper()
		w := httptest.NewRecorder()
		u.exec(w, name, "layout", page{Title: "Count", Nav: "count", Data: data})
		if w.Code != 200 {
			t.Fatalf("%s: status %d: %s", name, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	expect := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("page lacks %q", w)
			}
		}
	}

	run := store.CountRun{ID: 4, Query: "drosophila <muscle>", Keywords: []string{"RNAi", "screen*"}, Mode: "methods-only", Status: "done", CreatedAt: "2026-12-02 21:00:00"}
	sum := &countSummary{Found: 500, Read: 400, Searched: 120, Sources: "methods 120, no full text 280", Rows: []count.Row{
		{Keyword: "RNAi", Papers: 41, Total: 120, Percent: 34.2}, {Keyword: "screen*", Papers: 10, Total: 120, Percent: 8.3},
		{Keyword: "ANY keyword", Papers: 45, Total: 120, Percent: 37.5}, {Keyword: "ALL keywords", Papers: 6, Total: 120, Percent: 5},
	}}
	list := render("count", countListData{Mode: "fulltext", Keywords: "RNAi\nscreen*", Err: "Give a PubMed query.",
		Runs: []countRunView{{CountRun: run, Summary: sum}, {CountRun: store.CountRun{ID: 5, Query: "q", Keywords: []string{"x"}, Mode: "abstract", Status: "running"}}}})
	expect(list, `Count keywords</a>`, `value="fulltext" checked`, `Give a PubMed query.`, `href="/count/4"`,
		`drosophila &lt;muscle&gt;`, `Methods sections only`, `120 papers searched; RNAi 41/120`, `Running…`)

	d := countRunData{Run: run, Summary: sum, Show: "0", Label: "RNAi", Matched: 2, Papers: []countPaperRow{
		{countPaper: countPaper{PMID: "111", Title: "A screen", Authors: "Smith et al.", Year: "2020", Source: "methods", Hits: []bool{true, false}}},
		{countPaper: countPaper{PMID: "222", Title: "B", Source: "methods", Hits: []bool{true, true}}, Existing: &store.Paper{ID: 9, Citekey: "Doe2019"}},
	}}
	out := render("count_run", d)
	expect(out, `500 papers match in PubMed, the first 400 read`, `methods 120, no full text 280`, `34.2`,
		`style="width: 34.2%"`, `href="?show=any"`, `href="?show=all"`, `<tr class="current">`,
		`Papers mentioning RNAi`, `Smith et al. (2020)`, `hx-post="/count/4/add"`, `In your library as <a href="/papers/9">Doe2019</a>`,
		`<span class="kw">screen*</span>`, `/count/4/papers.csv`)

	running := render("count_run", countRunData{Run: store.CountRun{ID: 5, Query: "q", Keywords: []string{"x"}, Status: "running", Progress: "records 200/400"}})
	expect(running, `hx-get="/count/5/status"`, `hx-trigger="every 1s"`, `records 200/400`, `/count/5/stop`)

	failed := render("count_run", countRunData{Run: store.CountRun{ID: 6, Query: "q", Keywords: []string{"x"}, Status: "stopped", Error: "Stopped."}})
	expect(failed, `This count was stopped`)

	w := httptest.NewRecorder()
	u.partial(w, "count_run", "count_added", countAdded{Paper: store.Paper{ID: 3, Citekey: "Roe2021"}, Added: true})
	expect(w.Body.String(), `Added as <a href="/papers/3">Roe2021</a>`)
}

func TestSelectPapers(t *testing.T) {
	u := &UI{}
	papers := []countPaper{
		{PMID: "1", Searched: true, Hits: []bool{true, false}},
		{PMID: "2", Searched: true, Hits: []bool{true, true}},
		{PMID: "3", Searched: true, Hits: []bool{false, false}},
		{PMID: "4", Searched: false, Hits: []bool{false, false}},
	}
	for show, want := range map[string]string{"": "1 2", "any": "1 2", "all": "2", "1": "2", "0": "1 2", "9": "1 2"} {
		d := countRunData{Run: store.CountRun{Keywords: []string{"a", "b"}}, Show: show}
		u.selectPapers(&d, papers)
		var got []string
		for _, p := range d.Papers {
			got = append(got, p.PMID)
		}
		if strings.Join(got, " ") != want || d.Matched != len(got) {
			t.Errorf("show=%q: got %v (matched %d), want %s", show, got, d.Matched, want)
		}
	}
}
