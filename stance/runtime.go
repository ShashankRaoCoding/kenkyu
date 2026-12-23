// Package stance says whether a sentence from a paper supports or contradicts
// one being written. The judging is done by tenbin, a separate Python program
// that kenrei installs (when asked to), starts, and stops when it exits.
package stance

import (
	"context"
	"errors"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ShashankRaoCoding/kenrei/internal/child"
)

// Stage is how far along tenbin is.
type Stage string

const (
	Missing    Stage = "missing"    // not installed; Install would do it
	Installing Stage = "installing" // fetching tenbin and ONNX Runtime
	Loading    Stage = "loading"    // fetching the model the first time, then loading it
	Ready      Stage = "ready"
	Failed     Stage = "failed" // Err says why; Retry tries again
)

// The first start downloads the model, so it can take a while.
const startTimeout = 20 * time.Minute

// Status is what the set-up page shows.
type Status struct {
	Stage Stage
	Err   string // why, when Failed
	Waved bool   // the user chose to carry on without waiting
}

// Holding reports whether kenrei should show the set-up page instead of the
// page asked for.
func (s Status) Holding() bool { return s.Stage != Ready && !s.Waved }

// Reason is the last line of Err, which is where Python says what went wrong.
func (s Status) Reason() string {
	return strings.TrimSpace(s.Err[strings.LastIndexByte(s.Err, '\n')+1:])
}

// Runtime is the tenbin kenrei uses.
type Runtime struct {
	Command string // how to run tenbin; empty: $KENREI_TENBIN, else the one kenrei installed, else tenbin on PATH
	Home    string // folder kenrei installs tenbin in
	Logger  *log.Logger

	mu     sync.Mutex // guards the rest
	status Status
	proc   *child.Process
	base   *url.URL
	cancel context.CancelFunc // stops an install

	turn chan struct{} // holds a token while tenbin is judging
}

// New prepares a Runtime that installs into home. Call Begin to start it.
func New(home string, logger *log.Logger) *Runtime {
	return &Runtime{Home: home, Logger: logger, status: Status{Stage: Missing}, turn: make(chan struct{}, 1)}
}

// Begin starts tenbin in the background if it is installed. If it is not, it
// waits for Install, unless the user has already said they do not want it.
func (r *Runtime) Begin() {
	if _, err := r.command(); errors.Is(err, errNotInstalled) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.status = Status{Stage: Missing, Waved: r.declined()}
		return
	}
	r.Retry()
}

// Status is how things stand now.
func (r *Runtime) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

// Install fetches tenbin and then starts it, in the background.
func (r *Runtime) Install() {
	ctx, cancel := context.WithCancel(context.Background())
	if !r.enter(Installing, cancel) {
		cancel()
		return
	}
	os.Remove(r.declinedFile())
	go func() {
		defer cancel()
		if err := r.install(ctx); err != nil {
			r.fail(err)
			return
		}
		r.load()
	}()
}

// Retry starts tenbin again, installing it first if that is what is missing.
func (r *Runtime) Retry() {
	if _, err := r.command(); errors.Is(err, errNotInstalled) {
		r.Install()
		return
	}
	if r.enter(Loading, nil) {
		go r.load()
	}
}

// Wave lets the user carry on without waiting. Work under way continues. When
// there is none, kenrei remembers not to ask at the next start.
func (r *Runtime) Wave() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Waved = true
	if r.status.Stage == Missing || r.status.Stage == Failed {
		r.decline()
	}
}

// enter moves to a working stage, unless work is already under way or done.
func (r *Runtime) enter(s Stage, cancel context.CancelFunc) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.Stage != Missing && r.status.Stage != Failed {
		return false
	}
	r.status = Status{Stage: s}
	r.cancel = cancel
	return true
}

func (r *Runtime) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logf("kenrei: tenbin: %v", err)
	r.status.Stage, r.status.Err = Failed, err.Error()
}

// load starts tenbin and waits until it has its model.
func (r *Runtime) load() {
	r.mu.Lock()
	r.status.Stage = Loading
	r.mu.Unlock()

	argv, err := r.command()
	if err != nil {
		r.fail(err)
		return
	}
	argv = append(argv, "--serve", "--child", "--port", "0") // 0: any free port
	p, err := child.Start("tenbin", argv, []string{"HF_HUB_DISABLE_PROGRESS_BARS=1"}, startTimeout, r.logf)
	if err != nil {
		r.fail(err)
		return
	}
	base, err := url.Parse(p.Ready)
	if err != nil || base.Host == "" {
		p.Stop()
		r.fail(errors.New("tenbin did not say where it is listening"))
		return
	}

	r.mu.Lock()
	r.proc, r.base = p, base
	r.status.Stage, r.status.Err = Ready, ""
	r.mu.Unlock()
	r.logf("kenrei: tenbin is ready at %s", base)
	go r.watch(p)
}

// watch notices if tenbin ends while kenrei is running. Pages are not held
// again: suggestions go on without labels, and say so.
func (r *Runtime) watch(p *child.Process) {
	<-p.Exited
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.proc == p {
		r.proc, r.base = nil, nil
		r.status = Status{Stage: Failed, Err: "tenbin stopped", Waved: true}
	}
}

// Stop ends tenbin, and any install under way.
func (r *Runtime) Stop() {
	r.mu.Lock()
	p, cancel := r.proc, r.cancel
	r.proc, r.base = nil, nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if p != nil {
		p.Stop()
	}
}

func (r *Runtime) logf(format string, args ...any) {
	if r.Logger != nil {
		r.Logger.Printf(format, args...)
	}
}
