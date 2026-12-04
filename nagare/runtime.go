// Package nagare runs Nagare, the node editor for Python functions, inside
// kenkyu. Nagare's Python package (nagare/nagare) is embedded in the kenkyu
// binary, written out to the user's cache folder on first use and started
// with the Python on PATH. kenkyu serves its canvas at /nagare/ and asks it
// to run flows when a figure in a document needs drawing.
//
// Nagare starts only when a flow is opened or a figure has to be drawn, and
// stops with kenkyu: it exits when its stdin, a pipe from kenkyu, closes.
package nagare

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed nagare/*.py nagare/static examples/rnaseq.py
var files embed.FS

// Runtime is one Nagare process, started on demand.
type Runtime struct {
	Python string // interpreter; empty: $KENKYU_PYTHON, else python3, else python
	Nodes  string // folder whose .py files become nodes
	Logger *log.Logger

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	base   *url.URL
	exited chan struct{}
	stderr tail
	runMu  sync.Mutex // one run at a time from kenkyu; nagare runs one at a time anyway
}

// tail keeps the end of nagare's stderr, to explain a failed start.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

func (r *Runtime) logf(format string, args ...any) {
	if r.Logger != nil {
		r.Logger.Printf(format, args...)
	}
}

// ErrNoPython means no Python interpreter was found.
var ErrNoPython = errors.New("Flow needs Python 3.10 or later: none was found on PATH (set $KENKYU_PYTHON to choose one)")

func (r *Runtime) python() (string, error) {
	cands := []string{r.Python, os.Getenv("KENKYU_PYTHON"), "python3", "python"}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
		if r.Python != "" && c == r.Python {
			return "", fmt.Errorf("Python %q not found", c)
		}
	}
	return "", ErrNoPython
}

// Running reports whether nagare is up, without starting it.
func (r *Runtime) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.base != nil
}

// Start starts nagare if it is not running and returns its address.
func (r *Runtime) Start() (*url.URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.base != nil {
		return r.base, nil
	}
	py, err := r.python()
	if err != nil {
		return nil, err
	}
	pkg, err := extract()
	if err != nil {
		return nil, fmt.Errorf("unpacking nagare: %w", err)
	}
	if err := r.ensureNodes(); err != nil {
		return nil, err
	}

	cmd := exec.Command(py, "-m", "nagare", r.Nodes, "--port", "0", "--kenkyu")
	env := os.Environ()
	pp := pkg
	if old := os.Getenv("PYTHONPATH"); old != "" {
		pp += string(os.PathListSeparator) + old
	}
	env = append(env, "PYTHONPATH="+pp, "PYTHONUNBUFFERED=1", "MPLBACKEND=Agg")
	cmd.Env = env
	r.stderr = tail{}
	cmd.Stderr = io.MultiWriter(&r.stderr, logWriter{r})
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting nagare with %s: %w", py, err)
	}

	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sent := false
		for sc.Scan() {
			line := sc.Text()
			if !sent && strings.HasPrefix(line, "nagare: ready ") {
				ready <- strings.TrimSpace(strings.TrimPrefix(line, "nagare: ready "))
				sent = true
				continue
			}
			r.logf("nagare: %s", line)
		}
		if !sent {
			close(ready)
		}
	}()
	exited := make(chan struct{})
	go func() {
		err := cmd.Wait()
		r.mu.Lock()
		if r.cmd == cmd {
			r.cmd, r.base, r.stdin = nil, nil, nil
		}
		r.mu.Unlock()
		if err != nil {
			r.logf("nagare stopped: %v", err)
		}
		close(exited)
	}()

	select {
	case addr, ok := <-ready:
		if !ok {
			<-exited
			return nil, r.startError("nagare stopped while starting")
		}
		u, err := url.Parse(addr)
		if err != nil {
			cmd.Process.Kill()
			return nil, err
		}
		r.cmd, r.stdin, r.base, r.exited = cmd, stdin, u, exited
		r.logf("nagare: running at %s with nodes from %s", u, r.Nodes)
		return u, nil
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		return nil, r.startError("nagare did not start within 30 seconds")
	}
}

func (r *Runtime) startError(msg string) error {
	if t := r.stderr.String(); t != "" {
		lines := strings.Split(t, "\n")
		if len(lines) > 8 {
			lines = lines[len(lines)-8:]
		}
		return fmt.Errorf("%s:\n%s", msg, strings.Join(lines, "\n"))
	}
	return errors.New(msg)
}

type logWriter struct{ r *Runtime }

func (w logWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if line != "" {
			w.r.logf("nagare: %s", line)
		}
	}
	return len(p), nil
}

// Stop ends nagare, if it is running.
func (r *Runtime) Stop() {
	r.mu.Lock()
	cmd, stdin, exited := r.cmd, r.stdin, r.exited
	r.cmd, r.base, r.stdin = nil, nil, nil
	r.mu.Unlock()
	if cmd == nil {
		return
	}
	stdin.Close() // nagare exits when its stdin closes
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		cmd.Process.Kill()
	}
}

// ensureNodes makes the nodes folder on first use, with nagare's RNA-seq
// demo in it so the first flow has something to show.
func (r *Runtime) ensureNodes() error {
	if r.Nodes == "" {
		return errors.New("no folder for Flow's node functions")
	}
	if _, err := os.Stat(r.Nodes); err == nil {
		return nil
	}
	if err := os.MkdirAll(r.Nodes, 0o755); err != nil {
		return fmt.Errorf("making the nodes folder: %w", err)
	}
	demo, _ := files.ReadFile("examples/rnaseq.py")
	if err := os.WriteFile(filepath.Join(r.Nodes, "rnaseq.py"), demo, 0o644); err != nil {
		return err
	}
	r.logf("kenkyu: made %s for Flow's node functions, with nagare's RNA-seq demo", r.Nodes)
	return nil
}

var extractOnce struct {
	sync.Mutex
	dir string
}

// extract writes the embedded Python package to the cache folder, once per
// version of it, and returns the folder to put on PYTHONPATH.
func extract() (string, error) {
	extractOnce.Lock()
	defer extractOnce.Unlock()
	if extractOnce.dir != "" {
		return extractOnce.dir, nil
	}
	h := sha256.New()
	err := fs.WalkDir(files, "nagare", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := files.ReadFile(p)
		h.Write([]byte(p))
		h.Write(b)
		return err
	})
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	dir := filepath.Join(cache, "kenkyu", "nagare-"+hex.EncodeToString(h.Sum(nil))[:12])
	if _, err := os.Stat(filepath.Join(dir, "nagare", "__init__.py")); err == nil {
		extractOnce.dir = dir
		return dir, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), "nagare-tmp-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	err = fs.WalkDir(files, "nagare", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(tmp, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		// Another kenkyu got there first.
		if _, serr := os.Stat(filepath.Join(dir, "nagare", "__init__.py")); serr != nil {
			return "", err
		}
	}
	extractOnce.dir = dir
	return dir, nil
}

// Proxy serves nagare's canvas and API under prefix (such as "/nagare"),
// starting nagare if needed.
func (r *Runtime) Proxy(prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		base, err := r.Start()
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Flow could not start</title>
<body style="font:14px/1.5 system-ui,sans-serif;padding:1.5rem;max-width:46rem;color:#2b2925;background:#fbf9f4">
<h3 style="margin-top:0">Flow could not start</h3><pre style="white-space:pre-wrap;background:#f2ede3;padding:.75rem;border-radius:4px">%s</pre>
<p>Flow runs your Python functions with nagare, which needs Python 3.10 or later. Your node functions live in <code>%s</code>.</p></body>`,
				html.EscapeString(err.Error()), html.EscapeString(r.Nodes))
			return
		}
		p := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(base)
				pr.Out.URL.Path = "/" + strings.TrimPrefix(strings.TrimPrefix(pr.In.URL.Path, prefix), "/")
				pr.Out.URL.RawPath = ""
				pr.Out.Host = base.Host
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				http.Error(w, "nagare is not answering: "+err.Error(), http.StatusBadGateway)
			},
		}
		p.ServeHTTP(w, req)
	})
}

// Result is nagare's answer for one node.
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
		return nil, fmt.Errorf("asking nagare to run the flow: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Results map[string]Result `json:"results"`
		Error   string            `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("reading nagare's answer: %w", err)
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

// Key runs graph up to node, only if nagare is already running, and
// returns the node's cache key. Results come from nagare's cache unless
// something changed, so this is quick. ok is false when nagare is not
// running or the node did not finish.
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
