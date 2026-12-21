package figures

import (
	"encoding/json"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// SaveGraph saves what kenryu's canvas sends, the graph to run and the
// canvas's own JSON, and returns the graph's hash.
func SaveGraph(st *store.Store, flowID int64, graph, canvas json.RawMessage) (hash string, err error) {
	g, err := store.ParseFlowGraph(graph)
	if err != nil {
		return "", problem.From(problem.Invalid, err)
	}
	if !json.Valid(canvas) {
		canvas = nil
	}
	return st.SaveFlowGraph(flowID, g, string(canvas))
}

// Node is one node of a flow, for a figure picker.
type Node struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// Nodes lists a flow's nodes.
func Nodes(st *store.Store, flowID int64) ([]Node, error) {
	f, err := st.FlowByID(flowID)
	if err != nil {
		return nil, err
	}
	g, err := store.ParseFlowGraph([]byte(f.Graph))
	if err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, Node{ID: n.ID, Title: nodeTitle(f, n), Type: n.Type})
	}
	return out, nil
}
