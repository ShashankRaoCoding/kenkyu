package challenge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/ShashankRaoCoding/kensen/lookup"
	"github.com/ShashankRaoCoding/kensen/pubmed"
)

// Client asks PubMed through kensen's shared PubMed client. The zero value
// is ready to use; Base exists so tests can point it at a local server.
type Client struct {
	HTTP      *http.Client
	Base      string // default https://eutils.ncbi.nlm.nih.gov/entrez/eutils/
	UserAgent string
}

const (
	// Fetched is how many PubMed results are read and re-ranked.
	Fetched = 30
	// broadBelow: a strict search with fewer results than this is redone
	// in broad mode.
	broadBelow = 5
)

func (c *Client) pubmed() *pubmed.Client {
	return &pubmed.Client{HTTP: c.HTTP, Base: c.Base, UserAgent: c.UserAgent}
}

// Report is the outcome of one challenge.
type Report struct {
	Terms   []string // claim words used
	Query   string   // the PubMed query that was run
	Broad   bool     // the query needed any claim word rather than all
	Count   int      // PubMed's total for the query
	Results []Result // read and re-ranked, at most Fetched
}

// PubMedURL is the query on pubmed.ncbi.nlm.nih.gov, for reading on.
func (r Report) PubMedURL() string {
	return "https://pubmed.ncbi.nlm.nih.gov/?term=" + url.QueryEscape(r.Query)
}

// Challenge searches PubMed for evidence against claim. With query empty
// it builds one from the claim: every claim word first, and any claim word
// if that finds fewer than five papers. A non-empty query is run as given.
func (c *Client) Challenge(ctx context.Context, claim, query string) (Report, error) {
	rep := Report{Terms: Terms(claim)}
	if strings.TrimSpace(query) != "" {
		rep.Query = strings.TrimSpace(query)
		rep.Broad = !strings.Contains(rep.Query, " AND ") // only a hint for display
	} else {
		if len(rep.Terms) == 0 {
			return rep, fmt.Errorf("the claim has no words to search for")
		}
		rep.Query = Query(rep.Terms, false)
	}
	count, ids, err := c.search(ctx, rep.Query)
	if err != nil {
		return rep, err
	}
	if strings.TrimSpace(query) == "" && count < broadBelow && len(rep.Terms) > 1 {
		bq := Query(rep.Terms, true)
		if bcount, bids, err := c.search(ctx, bq); err == nil && bcount > count {
			rep.Query, rep.Broad, count, ids = bq, true, bcount, bids
		}
	}
	rep.Count = count
	if len(ids) == 0 {
		return rep, nil
	}
	arts, err := c.fetch(ctx, ids)
	if err != nil {
		return rep, err
	}
	rep.Results = Rank(arts, rep.Terms)
	return rep, nil
}

func (c *Client) search(ctx context.Context, term string) (int, []string, error) {
	return c.pubmed().Search(ctx, term, Fetched, "relevance")
}

func (c *Client) fetch(ctx context.Context, ids []string) ([]Article, error) {
	arts, err := c.pubmed().Fetch(ctx, ids, nil)
	if err != nil {
		return nil, err
	}
	return articles(arts), nil
}

// ParseESearch reads esearch.fcgi?retmode=json.
func ParseESearch(b []byte) (int, []string, error) { return pubmed.ParseESearch(b) }

// ParseEFetch reads efetch.fcgi?db=pubmed&retmode=xml.
func ParseEFetch(b []byte) ([]Article, error) {
	arts, err := pubmed.ParseEFetch(b)
	if err != nil {
		return nil, err
	}
	return articles(arts), nil
}

// articles turns PubMed records into challenge articles with kensen's
// paper metadata.
func articles(arts []pubmed.Article) []Article {
	out := make([]Article, 0, len(arts))
	for _, a := range arts {
		m := lookup.Meta{Title: a.Title, Venue: a.Journal, Year: a.Year, DOI: lookup.DOIIn(a.DOI), Source: "PubMed"}
		for _, au := range a.Authors {
			m.Authors = append(m.Authors, lookup.Author{Family: au.Family, Given: au.Given})
		}
		out = append(out, Article{PMID: a.PMID, Meta: m, Abstract: a.Abstract})
	}
	return out
}
