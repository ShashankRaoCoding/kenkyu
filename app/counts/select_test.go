package counts

import (
	"strings"
	"testing"
)

func TestChoose(t *testing.T) {
	paper := func(pmid string, searched bool, hits ...bool) Paper {
		return Paper{Record{PMID: pmid}, Outcome{Searched: searched, Hits: hits}}
	}
	papers := []Paper{
		paper("1", true, true, false),
		paper("2", true, true, true),
		paper("3", true, false, false),
		paper("4", false, false, false),
	}
	for show, want := range map[string]string{"": "1 2", "any": "1 2", "all": "2", "1": "2", "0": "1 2", "9": "1 2"} {
		s := choose([]string{"a", "b"}, papers, show)
		var got []string
		for _, p := range s.Papers {
			got = append(got, p.PMID)
		}
		if strings.Join(got, " ") != want || s.Matched != len(got) {
			t.Errorf("show=%q: got %v (matched %d), want %s", show, got, s.Matched, want)
		}
	}
}
