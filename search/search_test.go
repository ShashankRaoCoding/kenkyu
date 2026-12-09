package search

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	q := Parse(`However, GRN inference "AND" benchmarks rarely test downstream prediction (Pratapa et al., 2020) [3-5].`)
	want := []string{"grn", "inference", "benchmarks", "rarely", "test", "downstream", "prediction"}
	if !reflect.DeepEqual(q.Terms, want) {
		t.Errorf("terms = %q", q.Terms)
	}
	if q.Match != `"grn" OR "inference" OR "benchmarks" OR "rarely" OR "test" OR "downstream" OR "prediction"` {
		t.Errorf("match = %s", q.Match)
	}
}

func TestParseEmpty(t *testing.T) {
	if q := Parse("the of and (Smith, 2020)"); q.Match != "" || len(q.Terms) != 0 {
		t.Errorf("got %+v", q)
	}
}

func TestHighlightEscapes(t *testing.T) {
	got := HighlightHTML("a <b> \x02x\x03 & y")
	if string(got) != "a &lt;b&gt; <mark>x</mark> &amp; y" {
		t.Errorf("got %s", got)
	}
}

func TestStripPandoc(t *testing.T) {
	q := Parse("GRN inference fails [@Pratapa2020; @Doe2019, p. 4], as @Smith2020a showed.")
	want := []string{"grn", "inference", "fails", "showed"}
	if !reflect.DeepEqual(q.Terms, want) {
		t.Errorf("terms = %q", q.Terms)
	}
	if got := StripCitations("email me@example.org"); got != "email me@example.org" {
		t.Errorf("an address is not a citation: %q", got)
	}
}
