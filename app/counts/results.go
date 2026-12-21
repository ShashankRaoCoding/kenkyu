package counts

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/count"
	"github.com/ShashankRaoCoding/kenrei/pubmed"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Summary is a finished count's totals, as the library keeps them.
type Summary struct {
	Found    int         `json:"found"`
	Read     int         `json:"read"`
	Searched int         `json:"searched"`
	Sources  string      `json:"sources"` // "full text 30, abstract 80"
	Rows     []count.Row `json:"rows"`
}

// Paper is one paper a count read, as the library keeps it.
type Paper struct {
	Record
	Outcome
}

// Record is what PubMed says of a paper.
type Record struct {
	PMID    string `json:"pmid"`
	Year    string `json:"year,omitempty"`
	Title   string `json:"title,omitempty"`
	Authors string `json:"authors,omitempty"` // "Smith et al."
	Journal string `json:"journal,omitempty"`
	DOI     string `json:"doi,omitempty"`
	PMCID   string `json:"pmcid,omitempty"`
}

// Outcome is what the count found in a paper. Hits has one entry per keyword.
type Outcome struct {
	Source   string `json:"source"`
	Searched bool   `json:"searched"`
	Hits     []bool `json:"hits"`
}

func summarise(res count.Result) Summary {
	return Summary{Found: res.Found, Read: len(res.Papers), Searched: res.Searched, Sources: res.SourceLine(), Rows: res.Rows}
}

func papersOf(res count.Result) []Paper {
	out := make([]Paper, 0, len(res.Papers))
	for _, p := range res.Papers {
		out = append(out, Paper{
			Record: Record{PMID: p.PMID, Year: p.Year, Title: p.Title, Authors: shortAuthors(p.Authors),
				Journal: p.Journal, DOI: p.DOI, PMCID: p.PMCID},
			Outcome: Outcome{Source: p.Source, Searched: p.Searched, Hits: p.Hits},
		})
	}
	return out
}

func shortAuthors(as []pubmed.Author) string {
	switch len(as) {
	case 0:
		return ""
	case 1:
		return as[0].Family
	}
	return as[0].Family + " et al."
}

// ParseSummary reads a run's totals, or nil if it has none.
func ParseSummary(run store.CountRun) *Summary {
	var s Summary
	if run.Summary == "" || json.Unmarshal([]byte(run.Summary), &s) != nil {
		return nil
	}
	return &s
}

func parsePapers(run store.CountRun) ([]Paper, error) {
	var ps []Paper
	if err := json.Unmarshal([]byte(run.Papers), &ps); err != nil {
		return nil, fmt.Errorf("count %d: %w", run.ID, err)
	}
	return ps, nil
}

// WriteSummaryCSV writes a finished count's totals as kenrei count does.
func WriteSummaryCSV(w io.Writer, run store.CountRun) error {
	res, err := finished(run)
	if err != nil {
		return err
	}
	return count.WriteSummary(w, res)
}

// WritePapersCSV writes a finished count's papers as kenrei count does.
// Abstracts are not kept, so the abstract column is empty.
func WritePapersCSV(w io.Writer, run store.CountRun) error {
	res, err := finished(run)
	if err != nil {
		return err
	}
	papers, _ := parsePapers(run) // unreadable papers leave the header alone
	for _, p := range papers {
		res.Papers = append(res.Papers, count.Paper{
			Article: pubmed.Article{PMID: p.PMID, PMCID: p.PMCID, Year: p.Year, Title: p.Title, Journal: p.Journal, DOI: p.DOI},
			Source:  p.Source, Searched: p.Searched, Hits: p.Hits,
		})
	}
	return count.WritePapers(w, res)
}

// finished is a run as package count sees it, without its papers.
func finished(run store.CountRun) (count.Result, error) {
	sum := ParseSummary(run)
	if run.Status != "done" || sum == nil {
		return count.Result{}, problem.New(problem.NotReady, "this count has not finished")
	}
	return count.Result{Query: run.Query, Keywords: run.Keywords, Found: sum.Found, Searched: sum.Searched, Rows: sum.Rows}, nil
}
