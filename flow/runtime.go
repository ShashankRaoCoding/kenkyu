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
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"sync"

	"github.com/ShashankRaoCoding/kenrei/internal/child"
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

	runMu sync.Mutex // one run at a time
	mu    sync.Mutex // guards inUse
	inUse connection
}

// connection is the kenryu in use; the zero value is none.
type connection struct {
	base   *url.URL
	folder string         // its nodes folder
	own    *child.Process // nil when kenrei did not start it
}

func (r *Runtime) port() int {
	if r.Port == 0 {
		return DefaultPort
	}
	return r.Port
}

// Address is where kenryu is expected, such as http://127.0.0.1:8650/.
func (r *Runtime) Address() string { return fmt.Sprintf("http://127.0.0.1:%d/", r.port()) }

// Folder is the nodes folder of the kenryu in use, or kenrei's own when
// none is running yet.
func (r *Runtime) Folder() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inUse.folder != "" {
		return r.inUse.folder
	}
	return r.Nodes
}

// Start makes sure a kenryu is running and returns its address: one already
// on kenryu's port, or the installed one, started now.
func (r *Runtime) Start() (*url.URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inUse.own != nil || r.inUse.base != nil && r.probe() != nil {
		return r.inUse.base, nil
	}
	r.inUse.base = nil
	if in := r.probe(); in != nil {
		if err := r.usable(in); err != nil {
			return nil, err
		}
		r.adopt(in)
		return r.inUse.base, nil
	}
	return r.startOwn()
}

// usable says why whatever is on kenryu's port cannot be used, or nil.
func (r *Runtime) usable(in *info) error {
	switch {
	case in.Name != "kenryu":
		return fmt.Errorf("port %d is in use by something that is not kenryu (or a kenryu too old for kenrei: update it)", r.port())
	case in.Kenrei < Protocol:
		return fmt.Errorf("the kenryu running on port %d (version %s) is too old for kenrei: update it and restart it", r.port(), in.Version)
	}
	return nil
}

// adopt uses a kenryu that is already running. Call it with mu held.
func (r *Runtime) adopt(in *info) {
	base, _ := url.Parse(r.Address())
	r.inUse = connection{base: base, folder: in.Folder}
	r.logf("kenrei: using the kenryu %s already running at %s, with nodes from %s", in.Version, base, in.Folder)
}

// startOwn starts the installed kenryu. Call it with mu held.
func (r *Runtime) startOwn() (*url.URL, error) {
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
	p, err := launch(append(argv, r.Nodes, "--port", fmt.Sprint(r.port()), "--kenkyu"), r.port(), r.logf)
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse(r.Address())
	r.inUse = connection{base: base, folder: r.Nodes, own: p}
	go r.forget(p)
	r.logf("kenrei: started kenryu at %s with nodes from %s", base, r.Nodes)
	return base, nil
}

// forget stops using p once it has exited, so the next Start starts another.
func (r *Runtime) forget(p *child.Process) {
	<-p.Exited
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inUse.own == p {
		r.inUse = connection{}
	}
}

// Stop ends kenryu if kenrei started it. A kenryu that was already running
// is left alone.
func (r *Runtime) Stop() {
	r.mu.Lock()
	p := r.inUse.own
	r.inUse = connection{}
	r.mu.Unlock()
	if p != nil {
		p.Stop()
	}
}
