package pubmed

// Full text from PubMed Central, read in memory for searching and then let
// go: nothing is written to disk. PMC returns a body only for its
// open-access articles; for the rest there is no full text.

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/internal/xmltree"
)

const pmcBatch = 20

// FullText fetches the PMC articles for pmcids ("PMC123" or "123"), 20 at a
// time, and returns the searchable text of each by PMCID ("PMC123"). With
// methodsOnly, only Methods sections are kept, and an article with none
// has no entry. Articles PMC withholds are left out. progress, if set, is
// called after each batch. A batch that fails is reported to skipped and
// its articles are left out; the count goes on.
func (c *Client) FullText(ctx context.Context, pmcids []string, methodsOnly bool,
	progress func(done, total int), skipped func(err error)) (map[string]string, error) {
	out := map[string]string{}
	for start := 0; start < len(pmcids); start += pmcBatch {
		end := min(start+pmcBatch, len(pmcids))
		ids := make([]string, 0, end-start)
		for _, id := range pmcids[start:end] {
			ids = append(ids, strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(id)), "PMC"))
		}
		b, err := c.Get(ctx, "efetch.fcgi", url.Values{"db": {"pmc"}, "retmode": {"xml"}, "id": {strings.Join(ids, ",")}})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			if skipped != nil {
				skipped(fmt.Errorf("PMC batch %d-%d: %w", start+1, end, err))
			}
		} else if err := readPMC(b, methodsOnly, out); err != nil && skipped != nil {
			skipped(fmt.Errorf("PMC batch %d-%d: %w", start+1, end, err))
		}
		if progress != nil {
			progress(end, len(pmcids))
		}
	}
	return out, nil
}

func readPMC(b []byte, methodsOnly bool, out map[string]string) error {
	arts, err := xmltree.Split(b, "article")
	for _, raw := range arts {
		node, perr := xmltree.Parse(raw)
		if perr != nil {
			continue
		}
		pmcid := PMCID(node)
		if pmcid == "" {
			continue
		}
		if text, ok := ArticleText(node, methodsOnly); ok && strings.TrimSpace(text) != "" {
			out[pmcid] = text
		}
	}
	return err
}

// PMCID returns the PMCID ("PMC123") a PMC <article> declares.
func PMCID(art *xmltree.Node) string {
	pmcid := ""
	for _, id := range art.Child("front").FindAll("article-id") {
		v := strings.TrimSpace(id.Text())
		switch strings.ToLower(id.Get("pub-id-type")) {
		case "pmc", "pmcid", "pmcaid":
			if v != "" && !strings.HasPrefix(strings.ToUpper(v), "PMC") {
				v = "PMC" + v
			}
			if pmcid == "" || strings.HasPrefix(v, "PMC") {
				pmcid = strings.ToUpper(v)
			}
		}
	}
	return pmcid
}

var methodsTitle = regexp.MustCompile(`(?i)method|materials|experimental procedures|(?:fly|drosophila) (?:stocks|strains|genetics)`)

// ArticleText returns the searchable text of a PMC <article>, and false
// when PMC withheld the body (not open access). methodsOnly keeps just the
// Methods sections. From kazu.
func ArticleText(art *xmltree.Node, methodsOnly bool) (string, bool) {
	body := art.Child("body")
	if body.Text() == "" {
		return "", false
	}
	if methodsOnly {
		var parts []string
		// Topmost matching <sec> only, so nested subsections aren't counted twice.
		body.Walk(func(n *xmltree.Node) bool {
			if n.Name == "sec" && (strings.Contains(strings.ToLower(n.Get("sec-type")), "method") ||
				methodsTitle.MatchString(n.Child("title").Text())) {
				parts = append(parts, n.Text())
				return false
			}
			return true
		})
		return strings.Join(parts, " "), true
	}
	text := body.Text()
	if floats := art.Child("floats-group"); floats != nil { // figure and table captions
		text += " " + floats.Text()
	}
	return text, true
}
