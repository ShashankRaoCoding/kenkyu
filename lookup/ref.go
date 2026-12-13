// Package lookup turns a link to a paper into its metadata: a DOI, a
// doi.org / publisher / bioRxiv / arXiv / PubMed / PMC link, or any article
// page that carries the standard citation_* meta tags.
//
// Parsing a link (ParseRef) is pure. Resolving it (Resolver) is the only
// part of kenkyu that goes online, and only when you ask it to.
package lookup

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Kind is what a link identifies.
type Kind int

const (
	KindURL   Kind = iota // an article page with no identifier in the address
	KindDOI               // ID is a normalised (lower-case) DOI
	KindPMID              // ID is a PubMed ID
	KindPMCID             // ID is the number of a PMC ID, without "PMC"
)

// Ref is a parsed link.
type Ref struct {
	Kind Kind
	ID   string
	URL  string // the original link, when it was one
}

var ErrEmpty = errors.New("paste a DOI, or a link to the paper")

var (
	// A DOI: "10.", a registrant code, "/", then anything up to whitespace.
	doiRe = regexp.MustCompile(`(?i)\b(10\.\d{4,9}/[^\s"'<>]+)`)

	pmidRe   = regexp.MustCompile(`(?i)^(?:pmid:?\s*)?(\d{1,9})$`)
	pmcidRe  = regexp.MustCompile(`(?i)^(?:pmcid:?\s*)?pmc(\d+)$`)
	arxivRe  = regexp.MustCompile(`(?i)^(?:arxiv:\s*)?(\d{4}\.\d{4,5})(?:v\d+)?$`)
	arxivOld = regexp.MustCompile(`(?i)^(?:arxiv:\s*)?([a-z\-]+(?:\.[a-z]{2})?/\d{7})(?:v\d+)?$`)

	pubmedPath    = regexp.MustCompile(`^/(?:pubmed/)?(\d{1,9})/?$`)
	pmcPath       = regexp.MustCompile(`(?i)/(?:pmc/)?articles/PMC(\d+)`)
	arxivPath     = regexp.MustCompile(`(?i)^/(?:abs|pdf|html)/(.+?)(?:v\d+)?(?:\.pdf)?/?$`)
	europePMCPath = regexp.MustCompile(`/(?:abstract|article)/MED/(\d+)`)
	naturePath    = regexp.MustCompile(`^/articles/([A-Za-z0-9.\-]+?)(?:\.pdf)?/?$`)

	// Page or file suffixes publishers append to a DOI in their URLs.
	doiTail = regexp.MustCompile(`(?i)(?:/|\.full|\.full\.pdf|\.full-text|\.pdf|\.abstract|\.short|\.long|\+html|/full|/abstract|/epdf|/pdf|/meta|/references|/figures|/suppinfo|/full-text|/fulltext)+$`)
	// bioRxiv and medRxiv add a version, e.g. 10.1101/2020.01.01.123456v2.
	rxivVersion = regexp.MustCompile(`^(10\.1101/.+?)v\d+$`)
)

// ParseRef recognises what a pasted string points to. It never goes online.
func ParseRef(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "<>\"'")
	if s == "" {
		return Ref{}, ErrEmpty
	}

	// Bare identifiers.
	if m := pmcidRe.FindStringSubmatch(s); m != nil {
		return Ref{Kind: KindPMCID, ID: m[1]}, nil
	}
	if m := arxivRe.FindStringSubmatch(s); m != nil {
		return arxivRef(m[1], ""), nil
	}
	if m := arxivOld.FindStringSubmatch(s); m != nil {
		return arxivRef(m[1], ""), nil
	}
	if m := pmidRe.FindStringSubmatch(s); m != nil {
		return Ref{Kind: KindPMID, ID: m[1]}, nil
	}

	link := s
	if !strings.Contains(link, "://") && looksLikeHost(link) {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		// Not a link: a DOI typed or pasted on its own ("doi:10.…", "10.…").
		if d := DOIIn(s); d != "" {
			return Ref{Kind: KindDOI, ID: d}, nil
		}
		return Ref{}, errors.New("that is not a DOI, PubMed ID, arXiv ID or web link")
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	path := u.EscapedPath()
	if p, err := url.PathUnescape(path); err == nil {
		path = p
	}

	switch {
	case host == "pubmed.ncbi.nlm.nih.gov" || (host == "ncbi.nlm.nih.gov" && strings.HasPrefix(path, "/pubmed/")):
		if m := pubmedPath.FindStringSubmatch(path); m != nil {
			return Ref{Kind: KindPMID, ID: m[1], URL: s}, nil
		}
	case host == "pmc.ncbi.nlm.nih.gov" || host == "ncbi.nlm.nih.gov" || host == "europepmc.org":
		if m := pmcPath.FindStringSubmatch(path); m != nil {
			return Ref{Kind: KindPMCID, ID: m[1], URL: s}, nil
		}
		if host == "europepmc.org" {
			if m := europePMCPath.FindStringSubmatch(path); m != nil {
				return Ref{Kind: KindPMID, ID: m[1], URL: s}, nil
			}
		}
	case host == "arxiv.org" || host == "export.arxiv.org":
		if m := arxivPath.FindStringSubmatch(path); m != nil {
			return arxivRef(m[1], s), nil
		}
	case host == "nature.com":
		// nature.com/articles/s41586-020-2649-2 is DOI 10.1038/s41586-020-2649-2.
		if m := naturePath.FindStringSubmatch(path); m != nil {
			return Ref{Kind: KindDOI, ID: strings.ToLower("10.1038/" + m[1]), URL: s}, nil
		}
	}

	// Many publishers (doi.org, bioRxiv, Wiley, PLOS, Springer, Cell, PNAS,
	// Science, Taylor & Francis, Frontiers…) put the DOI in the address.
	if d := DOIIn(path); d != "" {
		return Ref{Kind: KindDOI, ID: d, URL: s}, nil
	}
	for _, vs := range u.Query() {
		for _, v := range vs {
			if d := DOIIn(v); d != "" {
				return Ref{Kind: KindDOI, ID: d, URL: s}, nil
			}
		}
	}
	return Ref{Kind: KindURL, URL: link}, nil
}

func arxivRef(id, link string) Ref {
	// arXiv registers a DOI for every paper; doi.org then serves its metadata.
	return Ref{Kind: KindDOI, ID: strings.ToLower("10.48550/arxiv." + id), URL: link}
}

func looksLikeHost(s string) bool {
	first := strings.SplitN(s, "/", 2)[0]
	return strings.Contains(first, ".") && !strings.HasPrefix(s, "10.") && !strings.ContainsAny(first, " :")
}

// DOIIn finds a DOI inside s (a URL path, a "doi:" string, a meta tag) and
// normalises it: lower case, with publisher page suffixes and trailing
// punctuation removed. It returns "" if there is none.
func DOIIn(s string) string {
	m := doiRe.FindString(s)
	if m == "" {
		return ""
	}
	d := trimPunct(m)
	for {
		t := doiTail.ReplaceAllString(d, "")
		if t == d {
			break
		}
		d = t
	}
	if v := rxivVersion.FindStringSubmatch(d); v != nil {
		d = v[1]
	}
	return strings.ToLower(d)
}

// trimPunct drops sentence punctuation after a DOI. A closing bracket is
// only dropped when it has no partner inside the DOI, since DOIs such as
// 10.1016/S0092-8674(20)30123-4 contain brackets of their own.
func trimPunct(d string) string {
	for d != "" {
		last := d[len(d)-1]
		switch {
		case strings.IndexByte(".,;:", last) >= 0:
			d = d[:len(d)-1]
		case last == ')' && strings.Count(d, "(") < strings.Count(d, ")"),
			last == ']' && strings.Count(d, "[") < strings.Count(d, "]"),
			last == '}' && strings.Count(d, "{") < strings.Count(d, "}"):
			d = d[:len(d)-1]
		default:
			return d
		}
	}
	return d
}
