package docx

import (
	"bytes"
	"reflect"
	"testing"

	td "github.com/ShashankRaoCoding/kenkyu/internal/testdocx"
)

func extract(t *testing.T, paras ...string) []Sentence {
	t.Helper()
	b := td.Build(paras...)
	s, err := Extract(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFieldCitation(t *testing.T) {
	got := extract(t, td.Para(
		td.Text("Background sentence without a citation. GRN inference methods perform poorly on benchmarks "),
		td.Field("(Pratapa et al., 2020)", td.Item{DOI: "10.1038/s41592-019-0690-6", Family: "Pratapa", Year: "2020"}),
		td.Text(". Another uncited sentence."),
	))
	if len(got) != 1 {
		t.Fatalf("want 1 cited sentence, got %d: %+v", len(got), got)
	}
	s := got[0]
	if s.Claim != "GRN inference methods perform poorly on benchmarks." {
		t.Errorf("claim = %q", s.Claim)
	}
	if s.Original != "GRN inference methods perform poorly on benchmarks (Pratapa et al., 2020)." {
		t.Errorf("original = %q", s.Original)
	}
	if len(s.Citations) != 1 || s.Citations[0].Source != "field" || s.Citations[0].Items[0].DOI != "10.1038/s41592-019-0690-6" {
		t.Errorf("citations = %+v", s.Citations)
	}
}

func TestContentControlCitationAfterFullStop(t *testing.T) {
	got := extract(t, td.Para(
		td.Text("Networks help prediction."),
		td.ContentControl("[1,2]", td.Item{Title: "Paper one", Family: "Alpha", Year: "2019"}, td.Item{Title: "Paper two", Family: "Beta", Year: "2021"}),
		td.Text(" Next sentence is here."),
	))
	if len(got) != 1 {
		t.Fatalf("got %d sentences: %+v", len(got), got)
	}
	if got[0].Claim != "Networks help prediction." {
		t.Errorf("claim = %q", got[0].Claim)
	}
	items := got[0].Citations[0].Items
	if len(items) != 2 || items[1].Family != "Beta" || items[1].Year != "2021" {
		t.Errorf("items = %+v", items)
	}
}

func TestPlainTextCitations(t *testing.T) {
	got := extract(t,
		td.Para(td.Text("Prior work e.g. on yeast showed this (Smith et al., 2020; Doe and Roe, 2019a, 2021). Uncited.")),
		td.Para(td.Text("Smith et al. (2020) argued the opposite. The survey ran (between 1990 and 2000) without citations.")),
		td.Para(td.Text("A numbered reference [12] is here.")),
	)
	if len(got) != 3 {
		t.Fatalf("got %d: %+v", len(got), got)
	}
	want := []Item{{Family: "Smith", Year: "2020"}, {Family: "Doe", Year: "2019"}, {Family: "Doe", Year: "2021"}}
	if !reflect.DeepEqual(got[0].Citations[0].Items, want) {
		t.Errorf("items = %+v", got[0].Citations[0].Items)
	}
	if got[0].Claim != "Prior work e.g. on yeast showed this." {
		t.Errorf("claim 0 = %q", got[0].Claim)
	}
	if got[1].Claim != "Smith et al. argued the opposite." || got[1].Citations[0].Items[0].Family != "Smith" {
		t.Errorf("narrative = %q %+v", got[1].Claim, got[1].Citations)
	}
	if got[2].Citations[0].Source != "numeric" || got[2].Claim != "A numbered reference is here." {
		t.Errorf("numeric = %+v", got[2])
	}
}

func TestSplitSentences(t *testing.T) {
	got := splitSentences("Fig. 2 shows it. Values were 3.5 and 4. Then J. Smith said so! Done")
	want := []string{"Fig. 2 shows it.", "Values were 3.5 and 4.", "Then J. Smith said so!", "Done"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}
