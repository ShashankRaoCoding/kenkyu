package figures

import (
	"strings"

	"github.com/ShashankRaoCoding/kenrei/store"
)

// Status is what the editor shows with a figure.
type Status struct {
	Source
	State
}

// Source is where a figure comes from.
type Source struct {
	Flow    int64  `json:"flow"`
	Name    string `json:"name,omitempty"`
	Node    string `json:"node"`
	Title   string `json:"title,omitempty"`
	Version int    `json:"version"` // 0: follows the flow
	Latest  int    `json:"latest"`  // the newest frozen version, 0 if none
}

// State is whether a figure can be trusted.
type State struct {
	// Missing says what no longer exists: "flow", "version" or "node".
	Missing string `json:"missing,omitempty"`
	// Changed: pinned, and the flow has been edited since that version.
	Changed bool `json:"changed"`
	// Stale: follows the flow, and the figure shown was drawn from an
	// earlier graph because redrawing failed.
	Stale   bool   `json:"stale"`
	Drawn   string `json:"drawn,omitempty"`
	Error   string `json:"error,omitempty"`
	Running bool   `json:"running"` // kenryu is running
}

// Status describes a figure without drawing it.
func (f *Figures) Status(ref Ref) Status {
	s := Status{
		Source: Source{Flow: ref.Flow, Node: ref.Node, Version: ref.Version},
		State:  State{Error: f.failures.get(ref)},
	}
	if f.renderer != nil {
		s.Running = f.renderer.Running()
	} else {
		s.Error = ErrOff.Error()
	}
	fl, err := f.st.FlowByID(ref.Flow)
	if err != nil {
		s.Missing = "flow"
		return s
	}
	s.Name = fl.Name
	s.Latest, _ = f.st.LatestFlowVersion(ref.Flow)
	if ref.Version > 0 {
		ver, err := f.st.FlowVersion(ref.Flow, ref.Version)
		if err != nil {
			s.Missing = "version"
			return s
		}
		s.Changed = ver.Hash != fl.Hash
		fl.Graph, fl.Canvas, fl.Hash = ver.Graph, ver.Canvas, ver.Hash // from here on, the flow as it was
	}
	g, err := store.ParseFlowGraph([]byte(fl.Graph))
	n, ok := g.Node(ref.Node)
	if err != nil || !ok {
		s.Missing = "node"
		return s
	}
	s.Title = nodeTitle(fl, n)
	if fig, err := f.st.FlowFigure(ref.Flow, ref.Version, ref.Node); err == nil {
		s.Drawn = fig.CreatedAt
		s.Stale = ref.Version == 0 && fig.Hash != fl.Hash
	}
	return s
}

// nodeTitle is the node's title on the canvas, or, when it has the default
// title (which the canvas doesn't store), the one kenryu gives its function:
// rnaseq.volcano_plot is "Volcano plot".
func nodeTitle(f store.Flow, n store.FlowNode) string {
	if t := f.NodeTitles()[n.ID]; t != "" {
		return t
	}
	name := n.Type[strings.LastIndex(n.Type, ".")+1:]
	name = strings.ReplaceAll(name, "_", " ")
	if name == "" {
		return "node " + n.ID
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
