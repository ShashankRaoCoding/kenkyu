package lookup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kensen/pubmed"
)

// Resolver fetches metadata for a Ref. The zero value is ready to use; the
// base URLs exist so tests can point it at a local server.
type Resolver struct {
	Client    *http.Client
	DOIBase   string // default https://doi.org/
	EUtilBase string // default https://eutils.ncbi.nlm.nih.gov/entrez/eutils/
	UserAgent string
}

const (
	defaultDOIBase   = "https://doi.org/"
	defaultEUtilBase = pubmed.DefaultBase
	defaultUA        = "kensen (https://github.com/ShashankRaoCoding/kensen)"
	maxBody          = 4 << 20
)

func (r *Resolver) client() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Lookup parses s and resolves it.
func (r *Resolver) Lookup(ctx context.Context, s string) (Ref, Meta, error) {
	ref, err := ParseRef(s)
	if err != nil {
		return ref, Meta{}, err
	}
	m, err := r.Resolve(ctx, ref)
	return ref, m, err
}

// Resolve fetches metadata. A DOI goes to doi.org; a PubMed or PMC id to
// NCBI, then to doi.org when the record has a DOI (for full given names);
// any other link is fetched and its citation meta tags read.
func (r *Resolver) Resolve(ctx context.Context, ref Ref) (Meta, error) {
	switch ref.Kind {
	case KindDOI:
		return r.byDOI(ctx, ref.ID)
	case KindPMID:
		return r.byNCBI(ctx, "pubmed", ref.ID, "PMID "+ref.ID)
	case KindPMCID:
		return r.byNCBI(ctx, "pmc", ref.ID, "PMC"+ref.ID)
	default:
		return r.byPage(ctx, ref.URL)
	}
}

// httpError is a non-2xx answer.
type httpError struct {
	Status int
	What   string
}

func (e *httpError) Error() string {
	return fmt.Sprintf("%s answered %d %s", e.What, e.Status, http.StatusText(e.Status))
}

func (r *Resolver) get(ctx context.Context, u, accept, what string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", or(r.UserAgent, defaultUA))
	resp, err := r.client().Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("could not reach %s: %w", what, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", &httpError{Status: resp.StatusCode, What: what}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, "", fmt.Errorf("reading from %s: %w", what, err)
	}
	return b, resp.Request.URL.String(), nil
}

func (r *Resolver) byDOI(ctx context.Context, doi string) (Meta, error) {
	// Keep "/" in the DOI; escape everything else that would break the path.
	path := strings.ReplaceAll(url.PathEscape(doi), "%2F", "/")
	b, _, err := r.get(ctx, or(r.DOIBase, defaultDOIBase)+path,
		"application/vnd.citationstyles.csl+json", "doi.org")
	var he *httpError
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		return Meta{DOI: doi}, fmt.Errorf("doi.org does not know DOI %s", doi)
	}
	if err != nil {
		return Meta{DOI: doi}, err
	}
	m, err := ParseCSL(b)
	if m.DOI == "" {
		m.DOI = doi
	}
	m.Source = "doi.org"
	return m, err
}

func (r *Resolver) byNCBI(ctx context.Context, db, id, label string) (Meta, error) {
	base := or(r.EUtilBase, defaultEUtilBase)
	nc := &pubmed.Client{Base: base}
	if base == pubmed.DefaultBase {
		// One rate limit for every NCBI call kensen makes.
		if err := pubmed.Throttle(ctx, nc.Params(nil).Get("api_key") != ""); err != nil {
			return Meta{}, err
		}
	}
	q := nc.Params(url.Values{"retmode": {"json"}, "db": {db}, "id": {id}})
	b, _, err := r.get(ctx, base+"esummary.fcgi?"+q.Encode(), "application/json", "NCBI")
	if err != nil {
		return Meta{}, err
	}
	m, err := ParseESummary(b, id)
	if err != nil {
		return m, err
	}
	m.Source = "PubMed"
	if db == "pmc" {
		m.Source = "PubMed Central"
	}
	if m.DOI != "" {
		// doi.org usually has full given names where PubMed has initials.
		if dm, err := r.byDOI(ctx, m.DOI); err == nil {
			return dm, nil
		}
	}
	return m, nil
}

func (r *Resolver) byPage(ctx context.Context, link string) (Meta, error) {
	b, final, err := r.get(ctx, link, "text/html,application/xhtml+xml", hostOf(link))
	var he *httpError
	if errors.As(err, &he) && (he.Status == http.StatusForbidden || he.Status == http.StatusUnauthorized) {
		return Meta{}, fmt.Errorf("%s would not let kensen read the page (%d); paste the paper's DOI instead", he.What, he.Status)
	}
	if err != nil {
		return Meta{}, err
	}
	// The address may have redirected to one with a DOI in it.
	if final != "" && final != link {
		if ref, err := ParseRef(final); err == nil && ref.Kind == KindDOI {
			if m, err := r.byDOI(ctx, ref.ID); err == nil {
				return m, nil
			}
		}
	}
	m, ok := PageMeta(string(b))
	if !ok {
		return Meta{}, fmt.Errorf("found no paper details on %s; paste the paper's DOI instead", hostOf(link))
	}
	if m.DOI != "" {
		if dm, err := r.byDOI(ctx, m.DOI); err == nil {
			return dm, nil
		}
	}
	m.Source = hostOf(link)
	if m.Title == "" {
		return m, fmt.Errorf("%s gives a DOI (%s) but doi.org could not be read; try again or fill in the details", m.Source, m.DOI)
	}
	return m, nil
}

// FromPage reads the <meta> tags of a page the user already has open, as
// sent by the "+ kensen" bookmarklet, so kensen never fetches the page
// itself: publishers that block programs, or that need the user's
// institutional login, still work. A DOI in the tags is looked up on doi.org
// for fuller details, the same as a pasted link; if that fails, the page's
// own tags are used.
func (r *Resolver) FromPage(ctx context.Context, link, metaHTML string) (Meta, error) {
	where := hostOf(link)
	if where == "" {
		where = "that page"
	}
	m, ok := PageMeta(metaHTML)
	if !ok {
		return Meta{}, fmt.Errorf("found no paper details on %s; paste the paper's DOI instead", where)
	}
	if m.DOI != "" {
		if dm, err := r.byDOI(ctx, m.DOI); err == nil {
			return dm, nil
		}
	}
	m.Source = where
	if m.Title == "" {
		return m, fmt.Errorf("%s gives a DOI (%s) but doi.org could not be read; try again or fill in the details", where, m.DOI)
	}
	return m, nil
}

func hostOf(link string) string {
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		return strings.TrimPrefix(u.Hostname(), "www.")
	}
	return link
}
