package flow

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Result is kenryu's answer for one node.
type Result struct {
	Status    string `json:"status"` // ok, error or waiting
	Error     string `json:"error"`
	Traceback string `json:"traceback"`
	Key       string `json:"key"` // cache key: function source, settings and inputs
	Summary   string `json:"summary"`
	Preview   struct {
		Kind string `json:"kind"` // image, table or text
		PNG  string `json:"png"`
	} `json:"preview"`
}

// Run runs what target needs in graph (plain graph JSON) and returns each
// node's result. dpi sets the resolution of figures.
func (r *Runtime) Run(ctx context.Context, graph string, target string, dpi int) (map[string]Result, error) {
	base, err := r.Start()
	if err != nil {
		return nil, err
	}
	r.runMu.Lock()
	defer r.runMu.Unlock()
	body, _ := json.Marshal(map[string]any{"graph": json.RawMessage(graph), "target": target, "dpi": dpi})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.JoinPath("api", "run").String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("asking kenryu to run the flow: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Results map[string]Result `json:"results"`
		Error   string            `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("reading kenryu's answer: %w", err)
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Results, nil
}

// Figure runs graph up to node and returns the node's figure as PNG, with
// the node's cache key.
func (r *Runtime) Figure(ctx context.Context, graph, node string, dpi int) (png []byte, key string, err error) {
	results, err := r.Run(ctx, graph, node, dpi)
	if err != nil {
		return nil, "", err
	}
	res, ok := results[node]
	if !ok {
		return nil, "", fmt.Errorf("the flow has no node %s", node)
	}
	switch {
	case res.Status == "error":
		return nil, "", fmt.Errorf("the node failed: %s", res.Error)
	case res.Status != "ok":
		return nil, "", fmt.Errorf("the node could not run: %s", res.Error)
	case res.Preview.Kind != "image":
		what := map[string]string{"table": "a table", "text": "text"}[res.Preview.Kind]
		if what == "" {
			what = "not a figure"
		}
		return nil, res.Key, fmt.Errorf("the node's output is %s, not a figure (%s)", what, res.Summary)
	}
	png, err = base64.StdEncoding.DecodeString(res.Preview.PNG)
	return png, res.Key, err
}

// Key runs graph up to node, only if a kenryu is running, and returns the
// node's cache key. Results come from kenryu's cache unless something
// changed, so this is quick. ok is false when no kenryu is running or the
// node did not finish.
func (r *Runtime) Key(ctx context.Context, graph, node string) (key string, ok bool) {
	if !r.Running() {
		return "", false
	}
	results, err := r.Run(ctx, graph, node, 110)
	if err != nil {
		return "", false
	}
	res, found := results[node]
	if !found || res.Status != "ok" {
		return "", false
	}
	return res.Key, true
}
