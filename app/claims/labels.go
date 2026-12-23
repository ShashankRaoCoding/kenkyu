package claims

import (
	"context"
	"math"

	"github.com/ShashankRaoCoding/kenrei/search"
	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// maxJudged is how many papers, best match first, are labelled.
const maxJudged = 20

// Judge says how a paper's sentence bears on the user's; *stance.Runtime does.
type Judge interface {
	Judge(ctx context.Context, pairs []stance.Pair) ([]stance.Verdict, error)
}

// Labelled is some papers of a claim that bear on the sentence the same way.
type Labelled struct {
	Answer  string // supports, contradicts or neutral; empty when nothing is known
	Percent int    // how sure tenbin is; 0 when it was not tenbin that said so
	Links   []store.Link
}

// Suggest finds the claims closest to a sentence and labels the papers behind
// them. Without a judge, or while it is not ready, papers have no label.
func Suggest(ctx context.Context, st *store.Store, judge Judge, sentence string) Matches {
	m := Search(st, sentence)
	verdicts := map[string]stance.Verdict{}
	if texts := paperTexts(m.Hits); judge != nil && len(texts) > 0 {
		yours := search.StripCitations(sentence)
		pairs := make([]stance.Pair, len(texts))
		for i, t := range texts {
			pairs[i] = stance.Pair{Paper: t, Yours: yours}
		}
		got, err := judge.Judge(ctx, pairs)
		m.Unlabelled = err != nil
		for i, v := range got {
			verdicts[texts[i]] = v
		}
	}
	for i := range m.Hits {
		m.Hits[i].Papers = group(m.Hits[i].Hit, verdicts)
	}
	return m
}

// paperText is what a paper says about a claim: the passage quoted from it,
// or the claim, which was written from the paper. A paper on record as
// contradicting the claim does not say the claim, so without a quote there is
// nothing to judge.
func paperText(c store.Claim, l store.Link) string {
	if l.Quote != "" {
		return l.Quote
	}
	if l.Type == stance.Contradicts {
		return ""
	}
	return c.Text
}

// paperTexts is what the first maxJudged papers say, each text once.
func paperTexts(hits []Hit) []string {
	var out []string
	seen := map[string]bool{}
	papers := 0
	for _, h := range hits {
		for _, l := range h.Links {
			if papers++; papers > maxJudged {
				return out
			}
			if t := paperText(h.Claim, l); t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// group puts a claim's papers with the same label together.
func group(h store.Hit, verdicts map[string]stance.Verdict) []Labelled {
	var out []Labelled
next:
	for _, l := range h.Links {
		var g Labelled
		if v, ok := verdicts[paperText(h.Claim, l)]; ok {
			g.Answer, g.Percent = v.Answer, int(math.Round(v.Score*100))
		} else if l.Type == stance.Contradicts {
			g.Answer = stance.Contradicts // on record in the library
		}
		for i := range out {
			if out[i].Answer == g.Answer && out[i].Percent == g.Percent {
				out[i].Links = append(out[i].Links, l)
				continue next
			}
		}
		g.Links = []store.Link{l}
		out = append(out, g)
	}
	return out
}
