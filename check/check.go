// Package check reads a cited sentence of a draft against the claim
// library, the way a compiler reads code against its declarations. Each
// cited sentence is matched to the claim it most likely makes (the best
// search hit that links one of the cited papers), and the sentence is then
// checked against what the library records about that claim:
//
//   - error: a cited paper contradicts the claim
//   - warning: strong wording ("demonstrates", "proves") on evidence that
//     only partially supports the claim, or rests on one paper
//   - warning: the claim is contested by a paper the sentence neither cites
//     nor acknowledges
//   - info: no claim links a cited paper to the sentence at all
//
// Every rule is a word list or a count, so each warning can say exactly
// why it appeared.
package check

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/challenge"
	"github.com/ShashankRaoCoding/kenkyu/search"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

// Library is what the checks read; *store.Store satisfies it.
type Library interface {
	Search(match string, limit int) ([]store.Hit, error)
	PaperByCitekey(key string) (store.Paper, error)
}

// Sentence is one cited sentence of a draft: its text as written, and the
// citekeys it cites.
type Sentence struct {
	Text string   `json:"text"`
	Keys []string `json:"keys"`
}

// Severities, as the editor shows them.
const (
	Error   = "error"
	Warning = "warning"
	Info    = "info"
)

// Diagnostic is one finding. Key or Word says what to underline; with
// neither, the whole sentence is meant.
type Diagnostic struct {
	Severity  string `json:"severity"`
	Kind      string `json:"kind"` // contradicts, overstated, single-source, contested, unmatched
	Message   string `json:"message"`
	Key       string `json:"key,omitempty"`
	Word      string `json:"word,omitempty"`
	ClaimID   int64  `json:"claim,omitempty"`
	ClaimText string `json:"claimText,omitempty"`
}

var (
	// Wording that asserts more than "suggests": certainty or causation.
	strongRe = regexp.MustCompile(`(?i)\b(?:demonstrat(?:e|es|ed|ing)|prov(?:e|es|ed|en|ing)|establish(?:es|ed)?|confirm(?:s|ed)?|show(?:s|ed|n)? that|conclusively|clearly|definitively|undoubtedly|unequivocally|certainly|always|never|caus(?:e|es|ed|ing)|determin(?:e|es|ed)|is responsible for|are responsible for|leads? to|results? in)\b`)
	// Wording that already hedges, so strong-wording checks stay quiet.
	hedgeRe = regexp.MustCompile(`(?i)\b(?:may|might|could|suggest(?:s|ed|ing)?|possibl[ey]|potentially|likely|appears?|seems?|indicat(?:e|es|ed)|(?:is|are|was|were) associated|associated with|partly|partially|in part|preliminary|tentative(?:ly)?|some evidence)\b`)
	// Wording that acknowledges disagreement.
	contrastRe = regexp.MustCompile(`(?i)\b(?:however|although|though|but|whereas|despite|conflicting|contested|debated|controversial|mixed|inconsistent|disputed|contrary|in contrast|not all|remains unclear|unclear|others? (?:have|has) (?:found|reported|argued)|other studies)\b`)
)

func cite(key string) string { return "@" + key }

func quote(s string) string { return "“" + strings.TrimSuffix(strings.TrimSpace(s), ".") + "”" }

// relevant: a hit counts as the claim the sentence makes only if it shares
// at least two words with it (one, for a sentence of one or two words).
func relevant(h store.Hit, nTerms int) bool {
	seen := map[string]bool{}
	for _, part := range strings.Split(h.Highlight, "\x02")[1:] {
		if i := strings.IndexByte(part, '\x03'); i > 0 {
			seen[strings.ToLower(part[:i])] = true
		}
	}
	need := 2
	if nTerms <= 2 {
		need = 1
	}
	return len(seen) >= need
}

// Check returns the diagnostics for one cited sentence.
func Check(lib Library, s Sentence) ([]Diagnostic, error) {
	if len(s.Keys) == 0 {
		return nil, nil
	}
	cited := map[string]bool{}
	for _, k := range s.Keys {
		cited[k] = true
	}
	q := search.Parse(s.Text)
	var hits []store.Hit
	if q.Match != "" {
		var err error
		if hits, err = lib.Search(q.Match, 20); err != nil {
			return nil, err
		}
	}

	// The claim the sentence makes: the best relevant hit that links a cited paper.
	var claim *store.Hit
	var citedLinks []store.Link
	for i := range hits {
		h := &hits[i]
		if !relevant(*h, len(q.Terms)) {
			continue
		}
		for _, l := range h.Links {
			if cited[l.Paper.Citekey] {
				citedLinks = append(citedLinks, l)
			}
		}
		if len(citedLinks) > 0 {
			claim = h
			break
		}
	}
	if claim == nil {
		return unmatched(lib, s.Keys)
	}

	c := claim.Claim
	at := func(d Diagnostic) Diagnostic {
		d.ClaimID, d.ClaimText = c.ID, c.Text
		return d
	}
	var out []Diagnostic
	acknowledges := contrastRe.MatchString(s.Text) || challenge.Negative(s.Text)
	hedged := hedgeRe.MatchString(s.Text)
	strong := ""
	if m := strongRe.FindString(s.Text); m != "" && !hedged {
		strong = m
	}

	// A cited paper contradicts the claim.
	full := false
	for _, l := range citedLinks {
		switch l.Type {
		case "contradicts":
			if !acknowledges {
				out = append(out, at(Diagnostic{Severity: Error, Kind: "contradicts", Key: l.Paper.Citekey,
					Message: fmt.Sprintf("%s contradicts this claim in your library: %s.", cite(l.Paper.Citekey), quote(c.Text))}))
			}
		case "supports":
			full = true
		}
	}

	// Strong wording on weak evidence.
	if strong != "" && len(out) == 0 {
		var backing []store.Link
		for _, l := range claim.Links {
			if l.Type != "contradicts" {
				backing = append(backing, l)
			}
		}
		switch {
		case !full:
			var keys []string
			for _, l := range citedLinks {
				if l.Type == "partially supports" {
					keys = append(keys, cite(l.Paper.Citekey))
				}
			}
			if len(keys) > 0 {
				out = append(out, at(Diagnostic{Severity: Warning, Kind: "overstated", Word: strong,
					Message: fmt.Sprintf("“%s” is stronger than the evidence: %s only partially %s %s. Consider “suggests” or “is associated with”.",
						strong, strings.Join(keys, " and "), map[bool]string{true: "supports", false: "support"}[len(keys) == 1], quote(c.Text))}))
			}
		case len(backing) == 1:
			out = append(out, at(Diagnostic{Severity: Warning, Kind: "single-source", Word: strong,
				Message: fmt.Sprintf("“%s” rests on one paper: only %s supports %s.", strong, cite(backing[0].Paper.Citekey), quote(c.Text))}))
		}
	}

	// Contested elsewhere, and the sentence does not say so.
	if !acknowledges {
		var against []string
		for _, l := range claim.Links {
			if l.Type == "contradicts" && !cited[l.Paper.Citekey] {
				against = append(against, cite(l.Paper.Citekey))
			}
		}
		if len(against) > 0 {
			verb := "contradicts"
			if len(against) > 1 {
				verb = "contradict"
			}
			out = append(out, at(Diagnostic{Severity: Warning, Kind: "contested",
				Message: fmt.Sprintf("Contested: %s %s %s, and this sentence does not say so.", strings.Join(against, " and "), verb, quote(c.Text))}))
		}
	}
	return out, nil
}

// unmatched reports cited papers that no claim connects to the sentence.
// Keys that are not in the library are left to the editor, which already
// marks them.
func unmatched(lib Library, keys []string) ([]Diagnostic, error) {
	var out []Diagnostic
	for _, k := range keys {
		if _, err := lib.PaperByCitekey(k); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, Diagnostic{Severity: Info, Kind: "unmatched", Key: k,
			Message: fmt.Sprintf("No claim in your library links %s to this sentence.", cite(k))})
	}
	return out, nil
}
