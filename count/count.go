// Package count measures what share of the papers for a PubMed query
// mention each keyword, in their abstracts (and, if asked, titles). It is
// kazu, brought into kenkyu: the same keyword rules and the same ratios,
// reading only PubMed records. No full text is downloaded and nothing is
// cached, so every run reads PubMed afresh.
package count

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/pubmed"
)

// Options is one count.
type Options struct {
	Query        string
	Keywords     []string
	IncludeTitle bool // search titles as well as abstracts
	Max          int  // most papers to read; 0 or more than pubmed.MaxSearch means pubmed.MaxSearch
}

// Paper is one paper and which keywords it mentions.
type Paper struct {
	pubmed.Article
	Searched bool   // false: no abstract (or title) to search, so left out of the totals
	Hits     []bool // one per keyword
}

// Row is one line of the summary: papers mentioning a keyword out of the
// papers searched.
type Row struct {
	Keyword string
	Papers  int
	Total   int
	Percent float64 // to one decimal place
}

// Ratio is "12/118".
func (r Row) Ratio() string { return fmt.Sprintf("%d/%d", r.Papers, r.Total) }

// Result is a finished count.
type Result struct {
	Query    string
	Keywords []string
	Found    int // PubMed's total for the query
	Papers   []Paper
	Searched int
	Rows     []Row // one per keyword, then ANY and ALL when there are several
}

// Compile checks and compiles keywords, dropping repeats.
func Compile(keywords []string) ([]string, []*regexp.Regexp, error) {
	var kws []string
	var res []*regexp.Regexp
	seen := map[string]bool{}
	for _, k := range keywords {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		re, err := compileKeyword(k)
		if err != nil {
			return nil, nil, fmt.Errorf("keyword %q: %w", k, err)
		}
		kws = append(kws, k)
		res = append(res, re)
	}
	if len(kws) == 0 {
		return nil, nil, fmt.Errorf("give at least one keyword")
	}
	return kws, res, nil
}

// Run searches PubMed, reads the records and counts. log, if set, gets
// progress lines.
func Run(ctx context.Context, c *pubmed.Client, o Options, log func(format string, a ...any)) (Result, error) {
	if log == nil {
		log = func(string, ...any) {}
	}
	if strings.TrimSpace(o.Query) == "" {
		return Result{}, fmt.Errorf("give a PubMed query")
	}
	kws, res, err := Compile(o.Keywords)
	if err != nil {
		return Result{}, err
	}
	max := o.Max
	if max <= 0 || max > pubmed.MaxSearch {
		max = pubmed.MaxSearch
	}
	log("Query: %s", o.Query)
	found, ids, err := c.Search(ctx, o.Query, max, "")
	if err != nil {
		return Result{}, err
	}
	if found > len(ids) {
		log("%d papers match; reading the first %d", found, len(ids))
	} else {
		log("%d papers match", found)
	}
	arts, err := c.Fetch(ctx, ids, func(done, total int) { log("  read %d/%d", done, total) })
	if err != nil {
		return Result{}, err
	}
	r := Tally(kws, res, arts, o.IncludeTitle)
	r.Query, r.Found = o.Query, found
	return r, nil
}

// Tally matches the keywords against each paper and sums up. Papers with
// no text to search are kept in Papers but left out of the totals.
func Tally(keywords []string, res []*regexp.Regexp, arts []pubmed.Article, includeTitle bool) Result {
	r := Result{Keywords: keywords}
	for _, a := range arts {
		text := a.Abstract
		if includeTitle {
			text = strings.TrimSpace(a.Title + " " + text)
		}
		p := Paper{Article: a, Searched: strings.TrimSpace(text) != "", Hits: make([]bool, len(res))}
		if p.Searched {
			r.Searched++
			for i, re := range res {
				p.Hits[i] = re.MatchString(text)
			}
		}
		r.Papers = append(r.Papers, p)
	}
	r.Rows = summarise(keywords, r.Papers, r.Searched)
	return r
}

func summarise(keywords []string, papers []Paper, n int) []Row {
	pct := func(h int) float64 {
		if n == 0 {
			return 0
		}
		return math.Round(1000*float64(h)/float64(n)) / 10
	}
	hits := make([]int, len(keywords))
	anyH, allH := 0, 0
	for _, p := range papers {
		if !p.Searched {
			continue
		}
		a, all := false, true
		for i, h := range p.Hits {
			if h {
				hits[i]++
			}
			a, all = a || h, all && h
		}
		if a {
			anyH++
		}
		if all {
			allH++
		}
	}
	var rows []Row
	for i, k := range keywords {
		rows = append(rows, Row{k, hits[i], n, pct(hits[i])})
	}
	if len(keywords) > 1 {
		rows = append(rows, Row{"ANY keyword", anyH, n, pct(anyH)}, Row{"ALL keywords", allH, n, pct(allH)})
	}
	return rows
}

// ---------- output ----------

// WriteSummary writes keyword, papers, total, ratio, percent.
func WriteSummary(w io.Writer, r Result) error {
	cw := csv.NewWriter(w)
	cw.Write([]string{"keyword", "papers", "total", "ratio", "percent"})
	for _, row := range r.Rows {
		cw.Write([]string{row.Keyword, fmt.Sprint(row.Papers), fmt.Sprint(row.Total), row.Ratio(), fmt.Sprintf("%.1f", row.Percent)})
	}
	cw.Flush()
	return cw.Error()
}

// WritePapers writes one row per paper with a yes/no column per keyword.
// Papers with nothing to search say so in the "searched" column.
func WritePapers(w io.Writer, r Result) error {
	cw := csv.NewWriter(w)
	cw.Write(append(append([]string{"pmid", "year", "title", "journal", "doi", "searched"}, r.Keywords...), "abstract"))
	for _, p := range r.Papers {
		rec := []string{p.PMID, p.Year, p.Title, p.Journal, p.DOI, yesNo(p.Searched)}
		for _, h := range p.Hits {
			rec = append(rec, yesNo(h))
		}
		cw.Write(append(rec, p.Abstract))
	}
	cw.Flush()
	return cw.Error()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// Report prints the table: ratio, percentage and a bar per keyword.
func Report(w io.Writer, r Result) {
	fmt.Fprintf(w, "\nRead %d papers; %d searched, %d had no abstract to search\n\n",
		len(r.Papers), r.Searched, len(r.Papers)-r.Searched)
	width := len("Keyword")
	for _, row := range r.Rows {
		width = max(width, len(row.Keyword))
	}
	width += 2
	fmt.Fprintf(w, "%-*s %12s %7s\n", width, "Keyword", "Ratio", "%")
	for _, row := range r.Rows {
		bar := strings.Repeat("█", int(math.Round(row.Percent/5)))
		fmt.Fprintf(w, "%-*s %12s %6.1f%%  %s\n", width, row.Keyword, row.Ratio(), row.Percent, bar)
	}
}
