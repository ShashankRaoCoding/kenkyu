package challenge

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenkyu/lookup"
)

// Client asks PubMed. The zero value is ready to use; Base exists so tests
// can point it at a local server.
type Client struct {
	HTTP      *http.Client
	Base      string // default https://eutils.ncbi.nlm.nih.gov/entrez/eutils/
	UserAgent string
}

const (
	defaultBase = "https://eutils.ncbi.nlm.nih.gov/entrez/eutils/"
	defaultUA   = "kenkyu (https://github.com/ShashankRaoCoding/kenkyu)"
	maxBody     = 16 << 20
	// Fetched is how many PubMed results are read and re-ranked.
	Fetched = 30
	// broadBelow: a strict search with fewer results than this is redone
	// in broad mode.
	broadBelow = 5
)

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

func (c *Client) get(ctx context.Context, endpoint string, q url.Values) ([]byte, error) {
	base := c.Base
	if base == "" {
		base = defaultBase
	}
	q.Set("tool", "kenkyu")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = defaultUA
	}
	req.Header.Set("User-Agent", ua)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach PubMed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PubMed answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBody))
}

func (c *Client) search(ctx context.Context, term string) (int, []string, error) {
	b, err := c.get(ctx, "esearch.fcgi", url.Values{
		"db": {"pubmed"}, "retmode": {"json"}, "sort": {"relevance"},
		"retmax": {fmt.Sprint(Fetched)}, "term": {term},
	})
	if err != nil {
		return 0, nil, err
	}
	return ParseESearch(b)
}

func (c *Client) fetch(ctx context.Context, ids []string) ([]Article, error) {
	b, err := c.get(ctx, "efetch.fcgi", url.Values{
		"db": {"pubmed"}, "retmode": {"xml"}, "rettype": {"abstract"}, "id": {strings.Join(ids, ",")},
	})
	if err != nil {
		return nil, err
	}
	arts, err := ParseEFetch(b)
	if err != nil {
		return nil, err
	}
	// Keep PubMed's relevance order, which efetch does not promise.
	byID := map[string]Article{}
	for _, a := range arts {
		byID[a.PMID] = a
	}
	out := make([]Article, 0, len(ids))
	for _, id := range ids {
		if a, ok := byID[id]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

// ParseESearch reads esearch.fcgi?retmode=json.
func ParseESearch(b []byte) (int, []string, error) {
	var r struct {
		Result struct {
			Count  string   `json:"count"`
			IDs    []string `json:"idlist"`
			Errors any      `json:"errorlist"`
			Error  string   `json:"ERROR"`
		} `json:"esearchresult"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, nil, fmt.Errorf("reading PubMed search: %w", err)
	}
	if r.Result.Error != "" {
		return 0, nil, fmt.Errorf("PubMed: %s", r.Result.Error)
	}
	var n int
	fmt.Sscan(r.Result.Count, &n)
	return n, r.Result.IDs, nil
}

// ---------- efetch XML ----------

type xmlText struct {
	Inner string `xml:",innerxml"`
	Label string `xml:"Label,attr"`
}

type pubmedSet struct {
	Articles []struct {
		Citation struct {
			PMID    string `xml:"PMID"`
			Article struct {
				Journal struct {
					Title string `xml:"Title"`
					Issue struct {
						Date struct {
							Year        string `xml:"Year"`
							MedlineDate string `xml:"MedlineDate"`
						} `xml:"PubDate"`
					} `xml:"JournalIssue"`
				} `xml:"Journal"`
				Title    xmlText   `xml:"ArticleTitle"`
				Abstract []xmlText `xml:"Abstract>AbstractText"`
				Authors  []struct {
					Last       string `xml:"LastName"`
					Fore       string `xml:"ForeName"`
					Initials   string `xml:"Initials"`
					Collective string `xml:"CollectiveName"`
				} `xml:"AuthorList>Author"`
				ELocations []struct {
					Type  string `xml:"EIdType,attr"`
					Value string `xml:",chardata"`
				} `xml:"ELocationID"`
			} `xml:"Article"`
		} `xml:"MedlineCitation"`
		IDs []struct {
			Type  string `xml:"IdType,attr"`
			Value string `xml:",chardata"`
		} `xml:"PubmedData>ArticleIdList>ArticleId"`
	} `xml:"PubmedArticle"`
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// inner turns an element's inner XML (which may hold <i>, <sup>...) into
// plain text.
func inner(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(s, ""))), " ")
}

var yearRe = regexp.MustCompile(`\b(1[89]|20)\d{2}\b`)

// ParseEFetch reads efetch.fcgi?db=pubmed&retmode=xml.
func ParseEFetch(b []byte) ([]Article, error) {
	var set pubmedSet
	if err := xml.Unmarshal(b, &set); err != nil {
		return nil, fmt.Errorf("reading PubMed records: %w", err)
	}
	out := make([]Article, 0, len(set.Articles))
	for _, pa := range set.Articles {
		c, a := pa.Citation, pa.Citation.Article
		m := lookup.Meta{
			Title:  strings.TrimSuffix(inner(a.Title.Inner), "."),
			Venue:  strings.TrimSpace(a.Journal.Title),
			Year:   strings.TrimSpace(a.Journal.Issue.Date.Year),
			Source: "PubMed",
		}
		if m.Year == "" {
			m.Year = yearRe.FindString(a.Journal.Issue.Date.MedlineDate)
		}
		for _, au := range a.Authors {
			switch {
			case au.Last != "":
				given := au.Fore
				if given == "" {
					given = au.Initials
				}
				m.Authors = append(m.Authors, lookup.Author{Family: au.Last, Given: given})
			case au.Collective != "":
				m.Authors = append(m.Authors, lookup.Author{Family: inner(au.Collective)})
			}
		}
		for _, id := range pa.IDs {
			if id.Type == "doi" {
				m.DOI = lookup.DOIIn(id.Value)
			}
		}
		if m.DOI == "" {
			for _, e := range a.ELocations {
				if e.Type == "doi" {
					m.DOI = lookup.DOIIn(e.Value)
				}
			}
		}
		parts := make([]string, 0, len(a.Abstract))
		for _, t := range a.Abstract {
			if s := inner(t.Inner); s != "" {
				parts = append(parts, s)
			}
		}
		out = append(out, Article{PMID: strings.TrimSpace(c.PMID), Meta: m, Abstract: strings.Join(parts, " ")})
	}
	return out, nil
}
