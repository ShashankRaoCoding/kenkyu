// Package flow connects kenrei to kenryu, the node editor for Python
// functions, installed on this machine. kenrei serves kenryu's canvas at
// /kenryu/ and asks it to run flows when a figure in a document needs
// drawing.
//
// kenryu listens on 127.0.0.1:8650. If a kenryu is already running there,
// kenrei uses it; otherwise kenrei starts the installed one the first time
// a flow is opened or a figure has to be drawn, and stops it on exit (it
// exits when its stdin, a pipe from kenrei, closes).
package flow

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// DefaultPort is where kenrei expects kenryu.
const DefaultPort = 8650

// Protocol is the version of kenryu's kenrei support this kenrei needs
// (kenryu's KENSEN_PROTOCOL, from /api/info).
const Protocol = 1

// Runtime is the kenryu kenrei uses, started on demand.
type Runtime struct {
	Command string // how to run kenryu; empty: $KENREI_KENRYU, else kenryu, else python3 -m kenryu
	Port    int    // 0: DefaultPort
	Nodes   string // folder whose .py files become nodes (when kenrei starts kenryu)
	Logger  *log.Logger

	mu     sync.Mutex
	cmd    *exec.Cmd // nil when kenrei did not start the kenryu in use
	stdin  io.WriteCloser
	base   *url.URL
	folder string // the nodes folder of the kenryu in use
	exited chan struct{}
	stderr tail
	runMu  sync.Mutex
}

// tail keeps the end of kenryu's stderr, to explain a failed start.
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

func (r *Runtime) port() int {
	if r.Port == 0 {
		return DefaultPort
	}
	return r.Port
}

// Address is where kenryu is expected, such as http://127.0.0.1:8650/.
func (r *Runtime) Address() string { return fmt.Sprintf("http://127.0.0.1:%d/", r.port()) }

// ErrNotInstalled means kenryu could not be found.
var ErrNotInstalled = errors.New("Flow needs kenryu installed on this machine: no kenryu command on PATH and python3 cannot import kenryu (pip install kenryu, or set $KENREI_KENRYU to the command that runs it)")

// command is how to run kenryu: the program and the arguments before kenryu's own.
func (r *Runtime) command() ([]string, error) {
	c := r.Command
	if c == "" {
		c = os.Getenv("KENREI_KENRYU")
	}
	if c == "" {
		c = os.Getenv("KENSEN_KENRYU") // its name before the rename to kenrei
	}
	if c != "" {
		f := strings.Fields(c)
		if _, err := exec.LookPath(f[0]); err != nil {
			return nil, fmt.Errorf("kenryu command %q not found", c)
		}
		return f, nil
	}
	if p, err := exec.LookPath("kenryu"); err == nil {
		return []string{p}, nil
	}
	for _, py := range []string{"python3", "python"} {
		if p, err := exec.LookPath(py); err == nil && exec.Command(p, "-c", "import kenryu").Run() == nil {
			return []string{p, "-m", "kenryu"}, nil
		}
	}
	return nil, ErrNotInstalled
}

// Running reports whether a kenryu is there to use, without starting one:
// one kenrei started, or one already running on kenryu's port.
func (r *Runtime) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return true
	}
	in := r.probe()
	if in == nil || in.Name != "kenryu" || in.Kenrei < Protocol {
		r.base, r.folder = nil, ""
		return false
	}
	if r.base == nil {
		r.base, _ = url.Parse(r.Address())
		r.folder = in.Folder
		r.logf("kenrei: using the kenryu %s already running at %s, with nodes from %s", in.Version, r.base, in.Folder)
	}
	return true
}

// Folder is the nodes folder of the kenryu in use, or kenrei's own when
// none is running yet.
func (r *Runtime) Folder() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.folder != "" {
		return r.folder
	}
	return r.Nodes
}

type info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kenrei  int    `json:"kenkyu"` // kenryu's field name: keep "kenkyu" until kenryu renames it
	Folder  string `json:"folder"`
}

// probe asks whatever listens on kenryu's port who it is.
func (r *Runtime) probe() *info {
	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Get(r.Address() + "api/info")
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var in info
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&in) != nil || in.Name != "kenryu" {
		return &info{} // something else, or a kenryu too old to say
	}
	return &in
}

// Start makes sure a kenryu is running and returns its address: one already
// on kenryu's port, or the installed one, started now.
func (r *Runtime) Start() (*url.URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.base != nil {
		if r.cmd != nil || r.probe() != nil {
			return r.base, nil
		}
		r.base = nil
	}
	base, _ := url.Parse(r.Address())

	if in := r.probe(); in != nil {
		switch {
		case in.Name != "kenryu":
			return nil, fmt.Errorf("port %d is in use by something that is not kenryu (or a kenryu too old for kenrei: update it)", r.port())
		case in.Kenrei < Protocol:
			return nil, fmt.Errorf("the kenryu running on port %d (version %s) is too old for kenrei: update it and restart it", r.port(), in.Version)
		}
		r.base, r.folder = base, in.Folder
		r.logf("kenrei: using the kenryu %s already running at %s, with nodes from %s", in.Version, base, in.Folder)
		return base, nil
	}

	argv, err := r.command()
	if err != nil {
		return nil, err
	}
	if r.Nodes == "" {
		return nil, errors.New("no folder for Flow's node functions")
	}
	if err := os.MkdirAll(r.Nodes, 0o755); err != nil {
		return nil, fmt.Errorf("making the nodes folder: %w", err)
	}
	args := append(argv[1:], r.Nodes, "--port", fmt.Sprint(r.port()), "--kenkyu")
	cmd := exec.Command(argv[0], args...)
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "MPLBACKEND=Agg")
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
		return nil, fmt.Errorf("starting kenryu (%s): %w", strings.Join(argv, " "), err)
	}

	ready := make(chan struct{}, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sent := false
		for sc.Scan() {
			line := sc.Text()
			if !sent && strings.HasPrefix(line, "kenryu: ready ") {
				ready <- struct{}{}
				sent = true
				continue
			}
			r.logf("kenryu: %s", line)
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
			r.cmd, r.base, r.stdin, r.folder = nil, nil, nil, ""
		}
		r.mu.Unlock()
		if err != nil {
			r.logf("kenryu stopped: %v", err)
		}
		close(exited)
	}()

	select {
	case _, ok := <-ready:
		if !ok {
			<-exited
			return nil, r.startError()
		}
		r.cmd, r.stdin, r.base, r.folder, r.exited = cmd, stdin, base, r.Nodes, exited
		r.logf("kenrei: started kenryu at %s with nodes from %s", base, r.Nodes)
		return base, nil
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		return nil, errors.New("kenryu did not start within 30 seconds")
	}
}

func (r *Runtime) startError() error {
	t := r.stderr.String()
	switch {
	case strings.Contains(t, "unrecognized arguments: --kenkyu"):
		return errors.New("the installed kenryu is too old for kenrei (it has no --kenkyu): update it")
	case strings.Contains(t, "Address already in use"):
		return fmt.Errorf("kenryu could not listen on port %d: something else is using it", r.port())
	case t == "":
		return errors.New("kenryu stopped while starting")
	}
	lines := strings.Split(t, "\n")
	if len(lines) > 8 {
		lines = lines[len(lines)-8:]
	}
	return fmt.Errorf("kenryu stopped while starting:\n%s", strings.Join(lines, "\n"))
}

type logWriter struct{ r *Runtime }

func (w logWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if line != "" {
			w.r.logf("kenryu: %s", line)
		}
	}
	return len(p), nil
}

// Stop ends kenryu if kenrei started it. A kenryu that was already running
// is left alone.
func (r *Runtime) Stop() {
	r.mu.Lock()
	cmd, stdin, exited := r.cmd, r.stdin, r.exited
	r.cmd, r.base, r.stdin, r.folder = nil, nil, nil, ""
	r.mu.Unlock()
	if cmd == nil {
		return
	}
	stdin.Close() // kenryu exits when its stdin closes
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		cmd.Process.Kill()
	}
}

// Proxy serves kenryu's canvas and API under prefix (such as "/kenryu"),
// starting kenryu if needed.
func (r *Runtime) Proxy(prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		base, err := r.Start()
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Flow could not start</title>
<body style="font:14px/1.5 system-ui,sans-serif;padding:1.5rem;max-width:46rem;color:#2b2925;background:#fbf9f4">
<h3 style="margin-top:0">Flow could not start</h3><pre style="white-space:pre-wrap;background:#f2ede3;padding:.75rem;border-radius:4px">%s</pre>
<p>Flow runs your Python functions with kenryu, installed on this machine, on port %d. Your node functions live in <code>%s</code>.</p></body>`,
				html.EscapeString(err.Error()), r.port(), html.EscapeString(r.Folder()))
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
				http.Error(w, "kenryu is not answering: "+err.Error(), http.StatusBadGateway)
			},
		}
		p.ServeHTTP(w, req)
	})
}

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
