package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed assets/setup.html
var setupPage []byte

//go:embed assets/icon.svg
var iconSVG []byte

// plugins are the tools kenkyu installs from PyPI, in order.
var plugins = []string{toolKensen, toolKenryu}

const (
	statePending = "pending"
	stateRunning = "running"
	stateDone    = "done"
	stateFailed  = "failed"

	maxLogLines = 300
)

type stepStatus struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

type setupStatus struct {
	Steps  []stepStatus `json:"steps"`
	Log    string       `json:"log"`
	Done   bool         `json:"done"`
	Failed bool         `json:"failed"`
}

// installer runs the setup steps and records progress for the page to poll.
type installer struct {
	mu     sync.Mutex
	steps  []stepStatus
	log    []string
	done   bool
	failed bool
}

func newInstaller() *installer {
	in := &installer{}
	in.steps = append(in.steps, stepStatus{Name: "python", Label: "Preparing Python", State: statePending})
	for _, p := range plugins {
		in.steps = append(in.steps, stepStatus{Name: p, Label: p, State: statePending})
	}
	return in
}

func (in *installer) snapshot() setupStatus {
	in.mu.Lock()
	defer in.mu.Unlock()
	return setupStatus{
		Steps:  append([]stepStatus(nil), in.steps...),
		Log:    strings.Join(in.log, "\n"),
		Done:   in.done,
		Failed: in.failed,
	}
}

func (in *installer) set(i int, state, errMsg string) {
	in.mu.Lock()
	in.steps[i].State, in.steps[i].Error = state, errMsg
	in.mu.Unlock()
}

func (in *installer) addLog(line string) {
	line = strings.TrimRight(line, "\r\n ")
	if line == "" {
		return
	}
	in.mu.Lock()
	in.log = append(in.log, line)
	if len(in.log) > maxLogLines {
		in.log = in.log[len(in.log)-maxLogLines:]
	}
	in.mu.Unlock()
}

// lineWriter turns a byte stream (pip's output) into log lines.
type lineWriter struct {
	in  *installer
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := strings.IndexAny(string(w.buf), "\r\n")
		if i < 0 {
			break
		}
		w.in.addLog(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

func (w *lineWriter) flush() { w.in.addLog(string(w.buf)); w.buf = nil }

// pipInstaller installs one package with the given interpreter, writing
// pip's output to out.
type pipInstaller func(ctx context.Context, python, pkg string, out io.Writer) error

func pipInstall(ctx context.Context, python, pkg string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, python, "-m", "pip", "install",
		"--upgrade", "--disable-pip-version-check", "--no-input", pkg)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

// run does the whole job: make sure a venv exists, then pip install each
// plugin. A failed plugin does not stop the next one, so the user sees every
// problem in one go.
func (in *installer) run(ctx context.Context, prepare func() (string, error), install pipInstaller) {
	defer func() {
		in.mu.Lock()
		in.done = true
		in.mu.Unlock()
	}()

	in.set(0, stateRunning, "")
	python, err := prepare()
	if err != nil {
		in.set(0, stateFailed, err.Error())
		in.addLog("error: " + err.Error())
		for i := 1; i < len(in.steps); i++ {
			in.set(i, stateFailed, "skipped")
		}
		in.mu.Lock()
		in.failed = true
		in.mu.Unlock()
		return
	}
	in.set(0, stateDone, "")

	for i, pkg := range plugins {
		idx := i + 1
		in.set(idx, stateRunning, "")
		in.addLog("$ pip install " + pkg)
		w := &lineWriter{in: in}
		err := install(ctx, python, pkg, w)
		w.flush()
		if err != nil {
			in.set(idx, stateFailed, "pip install "+pkg+" failed")
			in.addLog("error: " + err.Error())
			in.mu.Lock()
			in.failed = true
			in.mu.Unlock()
			continue
		}
		in.set(idx, stateDone, "")
	}
}

// setupHandler serves the page, its icon and the progress feed. Requests
// whose Host is not this loopback listener are refused, which stops other
// websites from reaching it through DNS rebinding.
func setupHandler(in *installer, port int, onDoneSeen func()) http.Handler {
	allowed := map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", port): true,
		fmt.Sprintf("localhost:%d", port): true,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(setupPage)
	})
	mux.HandleFunc("/icon.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write(iconSVG)
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		s := in.snapshot()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(s)
		if s.Done {
			onDoneSeen()
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !allowed[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// runSetup installs the plugins behind a small local web page.
func runSetup(l Layout, args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	noOpen := fs.Bool("no-open", false, "print the address instead of opening a browser")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("cannot start the setup page: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)

	in := newInstaller()
	var once sync.Once
	seen := make(chan struct{})
	srv := &http.Server{
		Handler:           setupHandler(in, port, func() { once.Do(func() { close(seen) }) }),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "kenkyu:", err)
		}
	}()

	fmt.Fprintln(os.Stderr, "kenkyu: setup page at", url)
	if !*noOpen {
		if err := openBrowser(url); err != nil {
			fmt.Fprintln(os.Stderr, "kenkyu: could not open a browser; open the address above yourself")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		in.run(ctx, func() (string, error) {
			interp, err := ResolveInterpreter(l)
			return interp.Path, err
		}, pipInstall)
		close(finished)
	}()
	<-finished

	// Give the page a moment to fetch the final state before closing.
	select {
	case <-seen:
		time.Sleep(time.Second)
	case <-time.After(20 * time.Second):
	}
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutCancel()
	_ = srv.Shutdown(shutCtx)

	if s := in.snapshot(); s.Failed {
		fmt.Fprintln(os.Stderr, s.Log)
		return errors.New("setup did not finish; see the messages above (run `kenkyu setup` to retry)")
	}
	fmt.Fprintln(os.Stderr, "kenkyu: kensen and kenryu are installed. Run `kenkyu` to start.")
	return nil
}

// openBrowser opens url in the user's default browser.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
