package claims

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/internal/testlib"
	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// fakeJudge answers from a table, and remembers what it was asked.
type fakeJudge struct {
	says  map[string]stance.Verdict // by the paper's sentence
	asked []stance.Pair
	err   error
}

func (f *fakeJudge) Judge(_ context.Context, pairs []stance.Pair) ([]stance.Verdict, error) {
	f.asked = append(f.asked, pairs...)
	if f.err != nil {
		return nil, f.err
	}
	out := make([]stance.Verdict, len(pairs))
	for i, p := range pairs {
		v, ok := f.says[p.Paper]
		if !ok {
			v = stance.Verdict{Answer: stance.Neutral, Score: 0.5}
		}
		out[i] = v
	}
	return out, nil
}

// library has one claim with three papers: A with no quote, B with a quote,
// and C on record as contradicting the claim, with no quote.
func library(t *testing.T) *store.Store {
	st := testlib.Open(t, store.Paper{Citekey: "A"}, store.Paper{Citekey: "B"}, store.Paper{Citekey: "C"})
	id, err := st.CreateClaim(store.Claim{Text: "Sleep improves memory"})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []struct{ key, typ, quote string }{
		{"A", "supports", ""}, {"B", "supports", "Naps did not help recall"}, {"C", "contradicts", ""},
	} {
		p, _ := st.PaperByCitekey(l.key)
		if err := st.AddLink(store.Link{ClaimID: id, PaperID: p.ID, Type: l.typ, Quote: l.quote}); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// labels is each paper's label in the first hit, by citekey.
func labels(m Matches) map[string]string {
	out := map[string]string{}
	for _, g := range m.Hits[0].Papers {
		for _, l := range g.Links {
			out[l.Paper.Citekey] = fmt.Sprintf("%s %d", g.Answer, g.Percent)
		}
	}
	return out
}

func TestSuggestLabelsPapers(t *testing.T) {
	j := &fakeJudge{says: map[string]stance.Verdict{
		"Sleep improves memory":    {Answer: stance.Supports, Score: 0.937},
		"Naps did not help recall": {Answer: stance.Contradicts, Score: 0.81},
	}}
	m := Suggest(context.Background(), library(t), j, "Sleep helps memory [@A].")
	got := labels(m)
	want := map[string]string{"A": "supports 94", "B": "contradicts 81", "C": "contradicts 0"}
	if fmt.Sprint(got) != fmt.Sprint(want) || m.Unlabelled {
		t.Errorf("got %v, want %v (unlabelled %v)", got, want, m.Unlabelled)
	}
	if len(j.asked) != 2 || j.asked[0].Yours != "Sleep helps memory  ." {
		t.Errorf("asked %q", j.asked)
	}
}

func TestASentenceThatSaysMoreIsPartiallySupported(t *testing.T) {
	const yours = "Sleep improves memory in adults"
	st := library(t)
	// Neither paper says as much as the sentence; only A's text follows from it.
	j := &judgeFunc{func(p stance.Pair) stance.Verdict {
		if p == (stance.Pair{Paper: yours, Yours: "Sleep improves memory"}) {
			return stance.Verdict{Answer: stance.Supports, Score: 0.97}
		}
		return stance.Verdict{Answer: stance.Neutral, Score: 0.99}
	}}
	got := labels(Suggest(context.Background(), st, j, yours))
	if got["A"] != "partially supports 97" || got["B"] != "neutral 99" {
		t.Errorf("%v", got)
	}
}

type judgeFunc struct {
	f func(stance.Pair) stance.Verdict
}

func (j *judgeFunc) Judge(_ context.Context, pairs []stance.Pair) ([]stance.Verdict, error) {
	out := make([]stance.Verdict, len(pairs))
	for i, p := range pairs {
		out[i] = j.f(p)
	}
	return out, nil
}

func TestSuggestWithoutTenbin(t *testing.T) {
	st := library(t)
	for name, j := range map[string]Judge{"not ready": &fakeJudge{err: errors.New("no")}, "turned off": nil} {
		m := Suggest(context.Background(), st, j, "Sleep helps memory.")
		got := labels(m)
		if got["A"] != " 0" || got["B"] != " 0" || got["C"] != "contradicts 0" {
			t.Errorf("%s: %v", name, got)
		}
		if m.Unlabelled != (j != nil) {
			t.Errorf("%s: unlabelled %v", name, m.Unlabelled)
		}
	}
}

func TestSuggestJudgesTheTopPapersOnly(t *testing.T) {
	st := testlib.Open(t)
	for i := range 5 {
		id, _ := st.CreateClaim(store.Claim{Text: fmt.Sprintf("Sleep improves memory in group %d", i)})
		for k := range 6 {
			key := fmt.Sprintf("P%d%d", i, k)
			st.UpsertPaper(store.Paper{Citekey: key})
			p, _ := st.PaperByCitekey(key)
			st.AddLink(store.Link{ClaimID: id, PaperID: p.ID, Type: "supports", Quote: "quote " + key})
		}
	}
	judged := map[string]bool{}
	j := &judgeFunc{func(p stance.Pair) stance.Verdict {
		judged[p.Paper] = true
		return stance.Verdict{Answer: stance.Contradicts, Score: 1}
	}}
	Suggest(context.Background(), st, j, "Sleep improves memory.")
	if len(judged) != maxJudged {
		t.Errorf("judged %d papers, want %d", len(judged), maxJudged)
	}
}
