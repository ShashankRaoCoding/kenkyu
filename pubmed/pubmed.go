// Package pubmed is kenkyu's one client for NCBI E-utilities: searching
// PubMed and reading its records. Every tool that asks NCBI goes through
// it, so they share NCBI's rate limit (3 requests a second, or 10 with an
// API key) instead of each keeping its own.
//
// Only PubMed records (titles, abstracts, authors, identifiers) are read.
// Nothing is cached on disk and no full text is downloaded.
package pubmed

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// DefaultBase is NCBI's E-utilities address.
const DefaultBase = "https://eutils.ncbi.nlm.nih.gov/entrez/eutils/"

const (
	defaultUA = "kenkyu (https://github.com/ShashankRaoCoding/kenkyu)"
	maxBody   = 64 << 20
	// MaxSearch is the most PMIDs one ESearch returns.
	MaxSearch  = 10000
	fetchBatch = 200
)

// Client talks to E-utilities. The zero value is ready to use: it reads
// $NCBI_API_KEY and $NCBI_EMAIL, which NCBI asks heavy users to set.
type Client struct {
	HTTP      *http.Client
	Base      string // default $KENSEN_EUTILS_BASE, else DefaultBase
	APIKey    string // default $NCBI_API_KEY
	Email     string // default $NCBI_EMAIL
	UserAgent string
	Retries   int // attempts per request, default 3
}

func (c *Client) base() string {
	if c.Base != "" {
		return c.Base
	}
	if b := os.Getenv("KENSEN_EUTILS_BASE"); b != "" { // for testing against a local server
		return b
	}
	return DefaultBase
}

func (c *Client) apiKey() string {
	if c.APIKey != "" {
		return c.APIKey
	}
	return os.Getenv("NCBI_API_KEY")
}

// Params adds the tool name, email and API key that NCBI asks for.
func (c *Client) Params(v url.Values) url.Values {
	if v == nil {
		v = url.Values{}
	}
	v.Set("tool", "kenkyu")
	email := c.Email
	if email == "" {
		email = os.Getenv("NCBI_EMAIL")
	}
	if email != "" {
		v.Set("email", email)
	}
	if k := c.apiKey(); k != "" {
		v.Set("api_key", k)
	}
	return v
}

// ---------- rate limit ----------

var limit struct {
	mu   sync.Mutex
	next time.Time
}

// Throttle waits for this process's next turn to call NCBI. It is shared by
// every Client, so tools running at once still keep within NCBI's limit.
func Throttle(ctx context.Context, withKey bool) error {
	gap := 340 * time.Millisecond
	if withKey {
		gap = 100 * time.Millisecond
	}
	limit.mu.Lock()
	now := time.Now()
	at := limit.next
	if at.Before(now) {
		at = now
	}
	limit.next = at.Add(gap)
	limit.mu.Unlock()
	if d := time.Until(at); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// ---------- requests ----------

// Get calls an E-utility (e.g. "esearch.fcgi") and returns the body.
// Network errors, 429 and 5xx answers are retried with a growing pause.
func (c *Client) Get(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	params = c.Params(params)
	retries := c.Retries
	if retries <= 0 {
		retries = 3
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			t := time.NewTimer(time.Duration(1<<(attempt-1)) * time.Second)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return nil, ctx.Err()
			}
		}
		if c.base() == DefaultBase {
			if err := Throttle(ctx, c.apiKey() != ""); err != nil {
				return nil, err
			}
		}
		body, retry, err := c.do(ctx, endpoint, params)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return nil, lastErr
}

func (c *Client) do(ctx context.Context, endpoint string, params url.Values) (body []byte, retry bool, err error) {
	enc := params.Encode()
	var req *http.Request
	if len(enc) < 1800 {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, c.base()+endpoint+"?"+enc, nil)
	} else { // long ID lists: POST avoids URL length limits
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.base()+endpoint, strings.NewReader(enc))
		if req != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if err != nil {
		return nil, false, err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = defaultUA
	}
	req.Header.Set("User-Agent", ua)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("could not reach PubMed: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, true, fmt.Errorf("reading PubMed's answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("PubMed answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		// A bad request will not get better by asking again.
		return nil, resp.StatusCode == 429 || resp.StatusCode >= 500, err
	}
	return b, false, nil
}

// ---------- search ----------

// Search runs a PubMed query and returns the total number of matches and
// up to max PMIDs (at most MaxSearch). sort is "" for PubMed's default
// order or e.g. "relevance".
func (c *Client) Search(ctx context.Context, term string, max int, sort string) (int, []string, error) {
	if max <= 0 || max > MaxSearch {
		max = MaxSearch
	}
	v := url.Values{"db": {"pubmed"}, "retmode": {"json"}, "retmax": {fmt.Sprint(max)}, "term": {term}}
	if sort != "" {
		v.Set("sort", sort)
	}
	b, err := c.Get(ctx, "esearch.fcgi", v)
	if err != nil {
		return 0, nil, err
	}
	return ParseESearch(b)
}

// ParseESearch reads esearch.fcgi?retmode=json.
func ParseESearch(b []byte) (int, []string, error) {
	var r struct {
		Result struct {
			Count string   `json:"count"`
			IDs   []string `json:"idlist"`
			Error string   `json:"ERROR"`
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

// ---------- records ----------

// Author is one author as PubMed lists them.
type Author struct{ Family, Given string }

// Article is one PubMed record.
type Article struct {
	PMID, PMCID, DOI string
	Title, Journal   string
	Year             string
	Authors          []Author
	Abstract         string
}

// Fetch reads the PubMed records for ids, 200 at a time, in the order of
// ids. IDs PubMed returns nothing for (books, withdrawn records) are left
// out. progress, if set, is called after each batch.
func (c *Client) Fetch(ctx context.Context, ids []string, progress func(done, total int)) ([]Article, error) {
	byID := map[string]Article{}
	for start := 0; start < len(ids); start += fetchBatch {
		end := min(start+fetchBatch, len(ids))
		b, err := c.Get(ctx, "efetch.fcgi", url.Values{
			"db": {"pubmed"}, "retmode": {"xml"}, "rettype": {"abstract"}, "id": {strings.Join(ids[start:end], ",")},
		})
		if err != nil {
			return nil, err
		}
		arts, err := ParseEFetch(b)
		if err != nil {
			return nil, err
		}
		for _, a := range arts {
			byID[a.PMID] = a
		}
		if progress != nil {
			progress(end, len(ids))
		}
	}
	// efetch does not promise to keep the order it was asked in.
	out := make([]Article, 0, len(ids))
	for _, id := range ids {
		if a, ok := byID[id]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

type xmlText struct {
	Inner string `xml:",innerxml"`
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

var (
	tagRe  = regexp.MustCompile(`<[^>]*>`)
	yearRe = regexp.MustCompile(`\b(1[89]|20)\d{2}\b`)
)

// Inner turns an element's inner XML (which may hold <i>, <sup>...) into
// plain text.
func Inner(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(s, ""))), " ")
}

// ParseEFetch reads efetch.fcgi?db=pubmed&retmode=xml.
func ParseEFetch(b []byte) ([]Article, error) {
	var set pubmedSet
	if err := xml.Unmarshal(b, &set); err != nil {
		return nil, fmt.Errorf("reading PubMed records: %w", err)
	}
	out := make([]Article, 0, len(set.Articles))
	for _, pa := range set.Articles {
		c, a := pa.Citation, pa.Citation.Article
		art := Article{
			PMID:    strings.TrimSpace(c.PMID),
			Title:   strings.TrimSuffix(Inner(a.Title.Inner), "."),
			Journal: strings.TrimSpace(a.Journal.Title),
			Year:    strings.TrimSpace(a.Journal.Issue.Date.Year),
		}
		if art.Year == "" {
			art.Year = yearRe.FindString(a.Journal.Issue.Date.MedlineDate)
		}
		for _, au := range a.Authors {
			switch {
			case au.Last != "":
				given := au.Fore
				if given == "" {
					given = au.Initials
				}
				art.Authors = append(art.Authors, Author{Family: au.Last, Given: given})
			case au.Collective != "":
				art.Authors = append(art.Authors, Author{Family: Inner(au.Collective)})
			}
		}
		for _, id := range pa.IDs {
			switch id.Type {
			case "doi":
				art.DOI = strings.TrimSpace(id.Value)
			case "pmc":
				art.PMCID = strings.TrimSpace(id.Value)
			}
		}
		if art.DOI == "" {
			for _, e := range a.ELocations {
				if e.Type == "doi" {
					art.DOI = strings.TrimSpace(e.Value)
				}
			}
		}
		parts := make([]string, 0, len(a.Abstract))
		for _, t := range a.Abstract {
			if s := Inner(t.Inner); s != "" {
				parts = append(parts, s)
			}
		}
		art.Abstract = strings.Join(parts, " ")
		out = append(out, art)
	}
	return out, nil
}
