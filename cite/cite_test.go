package cite

import (
	"reflect"
	"testing"
)

var lib = map[string]Ref{
	"Smith2020": {Key: "Smith2020", Authors: "Smith, John Adam", Year: "2020", Title: "Gene networks", Venue: "Genome Biology", DOI: "10.1/abc"},
	"Doe2019":   {Key: "Doe2019", Authors: "Doe, Ann; Roe, Bea", Year: "2019", Title: "A study", Venue: "Nature"},
	"Lee2018":   {Key: "Lee2018", Authors: "Lee, C.; Kim, D.; Park, E.; Choi, F.; Han, G.; Yoo, H.; Lim, I.", Year: "2018", Title: "Many hands.", Venue: "Cell."},
}

func style(t *testing.T, key string) Style {
	t.Helper()
	s, ok := Lookup(key)
	if !ok {
		t.Fatalf("no style %q", key)
	}
	return s
}

func TestInText(t *testing.T) {
	md := "Known [@Smith2020; @Doe2019]. As @Lee2018 showed [-@Lee2018]. Missing [@Nope]. Again [@Smith2020]."
	cases := map[string]string{
		"apa":       "Known (Smith, 2020; Doe & Roe, 2019). As Lee et al. (2018) showed (2018). Missing (Nope). Again (Smith, 2020).",
		"harvard":   "Known (Smith, 2020; Doe and Roe, 2019). As Lee et al. (2018) showed (2018). Missing (Nope). Again (Smith, 2020).",
		"vancouver": "Known [1,2]. As Lee et al. [3] showed [3]. Missing [Nope]. Again [1].",
		"nlm":       "Known [1,2]. As Lee et al. [3] showed [3]. Missing [Nope]. Again [1].",
	}
	for key, want := range cases {
		if got := style(t, key).RenderMarkdown(md, lib); got != want {
			t.Errorf("%s:\n got %q\nwant %q", key, got, want)
		}
	}
}

func TestRanges(t *testing.T) {
	s := style(t, "vancouver")
	refs := map[string]Ref{}
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		refs[k] = Ref{Key: k, Authors: "X, Y"}
	}
	nums := Number([]string{"a", "b", "c", "d", "e"})
	got := s.Group([]Item{{Key: "e"}, {Key: "a"}, {Key: "b"}, {Key: "c"}}, refs, nums)
	if got != "[1–3,5]" {
		t.Errorf("got %q", got)
	}
	if got := s.Group([]Item{{Key: "a"}, {Key: "b"}}, refs, nums); got != "[1,2]" {
		t.Errorf("two in a row: %q", got)
	}
}

func TestEntries(t *testing.T) {
	cases := []struct {
		style, key string
		want       []Run
	}{
		{"apa", "Smith2020", []Run{{Text: "Smith, J. A. (2020). Gene networks. "}, {Text: "Genome Biology", Italic: true}, {Text: ". https://doi.org/10.1/abc"}}},
		{"apa", "Doe2019", []Run{{Text: "Doe, A. & Roe, B. (2019). A study. "}, {Text: "Nature", Italic: true}, {Text: "."}}},
		{"harvard", "Doe2019", []Run{{Text: "Doe, A. and Roe, B. (2019) ‘A study’, "}, {Text: "Nature", Italic: true}, {Text: "."}}},
		{"vancouver", "Lee2018", []Run{{Text: "Lee C, Kim D, Park E, Choi F, Han G, Yoo H, et al. Many hands. Cell. 2018."}}},
		{"nlm", "Lee2018", []Run{{Text: "Lee C, Kim D, Park E, Choi F, Han G, Yoo H, Lim I. Many hands. Cell. 2018."}}},
		{"vancouver", "Smith2020", []Run{{Text: "Smith JA. Gene networks. Genome Biology. 2020. doi:10.1/abc"}}},
		{"nlm", "Smith2020", []Run{{Text: "Smith JA. Gene networks. Genome Biology. 2020. doi: 10.1/abc"}}},
	}
	for _, c := range cases {
		if got := style(t, c.style).Entry(lib[c.key], 1); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s:\n got %#v\nwant %#v", c.style, c.key, got, c.want)
		}
	}
}

func TestOrder(t *testing.T) {
	cited := []string{"Smith2020", "Nope", "Lee2018", "Doe2019"}
	keys := func(rs []Ref) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.Key)
		}
		return out
	}
	if got := keys(style(t, "apa").Order(cited, lib)); !reflect.DeepEqual(got, []string{"Doe2019", "Lee2018", "Smith2020"}) {
		t.Errorf("apa order %v", got)
	}
	if got := keys(style(t, "nlm").Order(cited, lib)); !reflect.DeepEqual(got, []string{"Smith2020", "Lee2018", "Doe2019"}) {
		t.Errorf("nlm order %v", got)
	}
}

func TestLookupFallsBack(t *testing.T) {
	if s, ok := Lookup("chicago"); ok || s.Key != "apa" {
		t.Errorf("unknown style: %v %v", s.Key, ok)
	}
	if s, _ := Lookup(" Vancouver "); s.Key != "vancouver" {
		t.Errorf("case and spaces: %v", s.Key)
	}
}
