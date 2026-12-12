package seed

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kensen/bib"
	"github.com/ShashankRaoCoding/kensen/eval"
	td "github.com/ShashankRaoCoding/kensen/internal/testdocx"
	"github.com/ShashankRaoCoding/kensen/store"
)

const library = `
@article{Pratapa2020, author = {Pratapa, Aditya and Murali, T. M.}, title = {Benchmarking algorithms for gene regulatory network inference}, doi = {10.1038/s41592-019-0690-6}, year = {2020}}
@article{Kang2021, author = {Kang, Y.}, title = {Benchmarking with downstream tasks}, year = {2021}}
@article{Smith2019a, author = {Smith, A.}, title = {First Smith paper}, year = {2019}}
@article{Smith2019b, author = {Smith, B.}, title = {Second Smith paper}, year = {2019}}
@article{Doe2018, author = {Doe, J.}, title = {Doe paper}, year = {2018}}
`

func TestSeedAndEval(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := bib.Import(st, library); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "thesis.docx")
	err = td.WriteFile(doc,
		td.Para(
			td.Text("Most GRN inference methods barely beat random predictors on single-cell data "),
			td.Field("(Pratapa et al., 2020)", td.Item{DOI: "10.1038/S41592-019-0690-6", Family: "Pratapa", Year: "2020"}),
			td.Text(". Benchmarks rarely ask whether networks help downstream tasks "),
			td.ContentControl("(Kang, 2021; Doe, 2018)", td.Item{Title: "Benchmarking with downstream tasks", Family: "Kang", Year: "2021"}, td.Item{Family: "Doe", Year: "2018"}),
			td.Text("."),
		),
		td.Para(td.Text("Smith showed something ambiguous (Smith, 2019). A paper we never imported said this (Nobody, 2001).")),
	)
	if err != nil {
		t.Fatal(err)
	}

	rep, err := Seed(st, doc, false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Sentences != 4 || rep.ClaimsCreated != 2 || rep.LinksAdded != 3 {
		t.Fatalf("report: %s", rep)
	}
	if got := rep.Rows[2].Ambiguous; len(got) != 1 || !strings.Contains(got[0], "Smith2019a / Smith2019b") {
		t.Errorf("ambiguous = %q", got)
	}
	if got := rep.Rows[3].Unmatched; len(got) != 1 || got[0] != "Nobody 2001" {
		t.Errorf("unmatched = %q", got)
	}

	// seeding twice reuses claims instead of duplicating them
	again, _ := Seed(st, doc, false)
	if again.ClaimsCreated != 0 || again.ClaimsReused != 2 {
		t.Errorf("second run: %s", again)
	}

	var key bytes.Buffer
	if err := WriteAnswerKey(&key, rep); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(key.String(), "\n"); lines != 3 { // header + 2 rows
		t.Errorf("answer key has %d lines:\n%s", lines, key.String())
	}

	cases, err := eval.ReadCases(strings.NewReader(
		"claim_id\tcitekeys\toriginal\trewrite\n" +
			"1\tPratapa2020\tx\tInference of regulatory networks from single cell data is barely better than random\n" +
			"2\tKang2021;Doe2018\tx\tDo the networks help on downstream tasks? Benchmarks rarely check.\n" +
			"3\tSmith2019a\tx\t\n"))
	if err != nil {
		t.Fatal(err)
	}
	sum, err := eval.Run(cases, eval.StoreSearcher(st))
	if err != nil {
		t.Fatal(err)
	}
	if sum.N != 2 || sum.Hit1 != 2 {
		t.Errorf("eval: %s %+v", sum, sum.Results)
	}
}
