// Package figures draws the figures that documents and decks show from
// flows, kenryu's graphs of Python functions. A document points at a figure
// the way a symlink points at a file:
//
//	![Volcano plot](/fig/3/7.png)     follows flow 3 as it is now
//	![Volcano plot](/fig/3@2/7.png)   pinned to flow 3's frozen version 2
//
// A figure that follows the flow is redrawn when the flow, or the code of a
// function it uses, changes. A pinned figure is drawn once and kept; its
// caption warns when the flow has changed since.
package figures

import (
	"context"
	"fmt"
	"time"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// DPI is the resolution figures are drawn at for documents.
const DPI = 200

const drawTimeout = 10 * time.Minute

// ErrOff means this kenrei has no kenryu to draw with.
var ErrOff = problem.New(problem.Unavailable, "Flow is not available in this kenrei")

// Renderer runs flows; *flow.Runtime is the real one.
type Renderer interface {
	// Figure draws a node, returning the picture and the node's cache key.
	Figure(ctx context.Context, graph, node string, dpi int) (png []byte, key string, err error)
	// Key is the node's cache key now, or ok false if that takes starting kenryu.
	Key(ctx context.Context, graph, node string) (key string, ok bool)
	Running() bool
}

// Ref names a figure: a node of a flow, as the flow is now (Version 0) or as
// it was frozen.
type Ref struct {
	Flow    int64
	Version int
	Node    string
}

// Figures draws figures and keeps them in the library.
type Figures struct {
	st       *store.Store
	renderer Renderer // nil when Flow is off
	failures failures
}

// New makes a Figures. A nil renderer turns drawing off.
func New(st *store.Store, r Renderer) *Figures { return &Figures{st: st, renderer: r} }

// Draw returns a figure, drawing it if needed. stale is true when drawing
// failed (err says why) but an older figure was there to return instead.
func (f *Figures) Draw(ctx context.Context, ref Ref) (fig store.FlowFigure, stale bool, err error) {
	if f.renderer == nil {
		return fig, false, ErrOff
	}
	ctx, cancel := context.WithTimeout(ctx, drawTimeout)
	defer cancel()
	if ref.Version > 0 {
		fig, err = f.drawPinned(ctx, ref)
	} else {
		fig, stale, err = f.drawFollowing(ctx, ref)
	}
	f.failures.set(ref, err)
	return fig, stale, err
}

// drawPinned returns a frozen version's figure, drawn at most once.
func (f *Figures) drawPinned(ctx context.Context, ref Ref) (store.FlowFigure, error) {
	if fig, err := f.st.FlowFigure(ref.Flow, ref.Version, ref.Node); err == nil {
		return fig, nil
	}
	ver, err := f.st.FlowVersion(ref.Flow, ref.Version)
	if err != nil {
		return store.FlowFigure{}, err
	}
	g, err := store.ParseFlowGraph([]byte(ver.Graph))
	if err != nil {
		return store.FlowFigure{}, err
	}
	if _, ok := g.Node(ref.Node); !ok {
		return store.FlowFigure{}, fmt.Errorf("version %d of the flow has no node %s: %w", ref.Version, ref.Node, store.ErrNotFound)
	}
	// The flow as it is now may be this very version, already drawn.
	if now, err := f.st.FlowFigure(ref.Flow, 0, ref.Node); err == nil && now.Hash == ver.Hash {
		return f.keep(ref, ver.Hash, now.NodeKey, now.PNG)
	}
	png, key, err := f.renderer.Figure(ctx, ver.Graph, ref.Node, DPI)
	if err != nil {
		return store.FlowFigure{}, err
	}
	return f.keep(ref, ver.Hash, key, png)
}

// drawFollowing returns the figure of the flow as it is now, redrawn if the
// flow or the functions behind the node changed.
func (f *Figures) drawFollowing(ctx context.Context, ref Ref) (fig store.FlowFigure, stale bool, err error) {
	fl, err := f.st.FlowByID(ref.Flow)
	if err != nil {
		return fig, false, err
	}
	g, err := store.ParseFlowGraph([]byte(fl.Graph))
	if err != nil {
		return fig, false, err
	}
	if _, ok := g.Node(ref.Node); !ok {
		return fig, false, fmt.Errorf("the flow has no node %s: %w", ref.Node, store.ErrNotFound)
	}
	graph := g.JSON()
	stored, storedErr := f.st.FlowFigure(ref.Flow, 0, ref.Node)
	if storedErr == nil && stored.Hash == fl.Hash && f.current(ctx, graph, stored) {
		return stored, false, nil
	}
	png, key, err := f.renderer.Figure(ctx, graph, ref.Node, DPI)
	if err != nil {
		return stored, storedErr == nil, err
	}
	fig, err = f.keep(ref, fl.Hash, key, png)
	return fig, false, err
}

// current reports whether a figure of an unchanged graph is still right. If
// kenryu is running anyway, ask (from its cache) whether the functions
// behind the node changed; if it is not, don't start Python just to show it.
func (f *Figures) current(ctx context.Context, graph string, stored store.FlowFigure) bool {
	key, ok := f.renderer.Key(ctx, graph, stored.Node)
	return !ok || key == stored.NodeKey
}

// keep saves a drawn figure in the library.
func (f *Figures) keep(ref Ref, hash, key string, png []byte) (store.FlowFigure, error) {
	fig := store.FlowFigure{FlowID: ref.Flow, Version: ref.Version, Node: ref.Node, Hash: hash, NodeKey: key, PNG: png}
	return fig, f.st.SaveFlowFigure(fig)
}

// Freeze pins: it freezes the flow as it is now, or finds the frozen version
// that matches it. Given a node, it also draws that node's figure for the
// version, so it is kept from now on; drawErr says why it could not.
func (f *Figures) Freeze(ctx context.Context, flowID int64, node string) (version int, drawErr, err error) {
	version, err = f.st.FreezeFlow(flowID)
	if err != nil || node == "" || f.renderer == nil {
		return version, nil, err
	}
	_, _, drawErr = f.Draw(ctx, Ref{Flow: flowID, Version: version, Node: node})
	return version, drawErr, nil
}
