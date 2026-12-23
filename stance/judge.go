package stance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// What tenbin can answer.
const (
	Supports    = "supports"
	Contradicts = "contradicts"
	Neutral     = "neutral"
)

// Pair is one question: does the paper's sentence support yours? The order
// matters, and is the order tenbin wants.
type Pair struct{ Paper, Yours string }

// Verdict is tenbin's answer, with how sure it is of it, from 0 to 1.
type Verdict struct {
	Answer string
	Score  float64
}

// ErrNotReady means tenbin is not running, or not yet.
var ErrNotReady = errors.New("tenbin is not ready")

const judgeTimeout = 15 * time.Second

// Judge answers each pair, in order. Requests take turns, so one whose page
// has moved on (ctx is done) is dropped rather than worked on.
func (r *Runtime) Judge(ctx context.Context, pairs []Pair) ([]Verdict, error) {
	r.mu.Lock()
	base := r.base
	r.mu.Unlock()
	if base == nil {
		return nil, ErrNotReady
	}
	ctx, cancel := context.WithTimeout(ctx, judgeTimeout)
	defer cancel()
	select {
	case r.turn <- struct{}{}:
		defer func() { <-r.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out, err := ask(ctx, base.JoinPath("api", "judge").String(), pairs)
	if err != nil && ctx.Err() == nil {
		r.logf("kenrei: tenbin: %v", err)
	}
	return out, err
}

// ask sends the pairs to tenbin.
func ask(ctx context.Context, url string, pairs []Pair) ([]Verdict, error) {
	send := struct {
		Pairs [][2]string `json:"pairs"`
	}{make([][2]string, len(pairs))}
	for i, p := range pairs {
		send.Pairs[i] = [2]string{p.Paper, p.Yours}
	}
	body, err := json.Marshal(send)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	var got struct {
		Error    string `json:"error"`
		Verdicts []struct {
			Answer string             `json:"answer"`
			Scores map[string]float64 `json:"scores"`
		} `json:"verdicts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return nil, fmt.Errorf("reading its answer: %w", err)
	}
	if res.StatusCode != http.StatusOK || len(got.Verdicts) != len(pairs) {
		return nil, fmt.Errorf("asked about %d pairs, got %d answers (%s) %s", len(pairs), len(got.Verdicts), res.Status, got.Error)
	}
	out := make([]Verdict, len(pairs))
	for i, v := range got.Verdicts {
		out[i] = Verdict{Answer: v.Answer, Score: v.Scores[v.Answer]}
	}
	return out, nil
}
