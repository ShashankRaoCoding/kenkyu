// Package eval measures search quality: for each rewritten draft sentence,
// does a claim linked to the cited paper appear in the top results?
package eval

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/search"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

// Case is one test sentence and the citekeys that count as correct.
type Case struct {
	Rewrite  string
	Citekeys []string
}

// ReadCases reads a TSV with at least "rewrite" and "citekeys" columns
// (citekeys separated by ';'). Rows with an empty rewrite are skipped.
func ReadCases(r io.Reader) ([]Case, error) {
	cr := csv.NewReader(r)
	cr.Comma = '\t'
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("reading header: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	ri, ok1 := col["rewrite"]
	ki, ok2 := col["citekeys"]
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("need 'rewrite' and 'citekeys' columns, got %v", header)
	}
	var out []Case
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if ri >= len(rec) || ki >= len(rec) || strings.TrimSpace(rec[ri]) == "" {
			continue
		}
		var keys []string
		for _, k := range strings.Split(rec[ki], ";") {
			if k = strings.TrimSpace(k); k != "" {
				keys = append(keys, k)
			}
		}
		out = append(out, Case{Rewrite: strings.TrimSpace(rec[ri]), Citekeys: keys})
	}
	return out, nil
}

// Rank returns the 1-based position of the first hit linked to any of the
// wanted citekeys, or 0 if none is.
func Rank(hits []store.Hit, want []string) int {
	w := map[string]bool{}
	for _, k := range want {
		w[k] = true
	}
	for i, h := range hits {
		for _, l := range h.Links {
			if w[l.Paper.Citekey] {
				return i + 1
			}
		}
	}
	return 0
}

// Result is the outcome for one case.
type Result struct {
	Case Case
	Rank int // 0 = not found in the results fetched
	Top  []string
}

// Summary aggregates results.
type Summary struct {
	N                 int
	Hit1, Hit3, Hit10 int
	MRR               float64
	Results           []Result
}

func (s Summary) String() string {
	if s.N == 0 {
		return "no cases with a rewrite"
	}
	pct := func(n int) string { return fmt.Sprintf("%d/%d (%.0f%%)", n, s.N, 100*float64(n)/float64(s.N)) }
	return fmt.Sprintf("top-1 %s   top-3 %s   top-10 %s   MRR %.3f", pct(s.Hit1), pct(s.Hit3), pct(s.Hit10), s.MRR)
}

// Searcher is anything that turns a draft sentence into ranked hits.
type Searcher func(sentence string, limit int) ([]store.Hit, error)

// StoreSearcher is the v0.1 search: FTS5 + BM25.
func StoreSearcher(st *store.Store) Searcher {
	return func(sentence string, limit int) ([]store.Hit, error) {
		return st.Search(search.Parse(sentence).Match, limit)
	}
}

// Run evaluates every case.
func Run(cases []Case, find Searcher) (Summary, error) {
	var s Summary
	for _, c := range cases {
		hits, err := find(c.Rewrite, 10)
		if err != nil {
			return s, fmt.Errorf("%q: %w", c.Rewrite, err)
		}
		r := Result{Case: c, Rank: Rank(hits, c.Citekeys)}
		for i, h := range hits {
			if i == 3 {
				break
			}
			var keys []string
			for _, l := range h.Links {
				keys = append(keys, l.Paper.Citekey)
			}
			r.Top = append(r.Top, strings.Join(keys, ","))
		}
		s.N++
		if r.Rank == 1 {
			s.Hit1++
		}
		if r.Rank >= 1 && r.Rank <= 3 {
			s.Hit3++
		}
		if r.Rank >= 1 {
			s.Hit10++
			s.MRR += 1 / float64(r.Rank)
		}
		s.Results = append(s.Results, r)
	}
	if s.N > 0 {
		s.MRR /= float64(s.N)
	}
	return s, nil
}
