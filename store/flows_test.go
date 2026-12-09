package store

import (
	"errors"
	"strconv"
	"testing"
)

func TestFlowGraphHashIgnoresOrder(t *testing.T) {
	a, err := ParseFlowGraph([]byte(`{"nodes":[{"id":"10","type":"m.b","params":{"y":2,"x":1}},{"id":"2","type":"m.a"}],
		"links":[{"from":"2","out":0,"to":"10","input":"data"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ParseFlowGraph([]byte(`{"links":[{"to":"10","input":"data","from":"2","out":0}],
		"nodes":[{"id":"2","type":"m.a","params":{}},{"id":"10","type":"m.b","params":{"x":1,"y":2}}]}`))
	if a.Hash() != b.Hash() {
		t.Errorf("same graph, different hashes:\n%s\n%s", a.JSON(), b.JSON())
	}
	if a.Nodes[0].ID != "2" {
		t.Errorf("nodes not in id order: %+v", a.Nodes)
	}
	c, _ := ParseFlowGraph([]byte(`{"nodes":[{"id":"10","type":"m.b","params":{"y":3,"x":1}},{"id":"2","type":"m.a"}],
		"links":[{"from":"2","out":0,"to":"10","input":"data"}]}`))
	if a.Hash() == c.Hash() {
		t.Error("a changed setting should change the hash")
	}
	if e, _ := ParseFlowGraph(nil); e.Hash() != (FlowGraph{}).Hash() || e.JSON() != `{"nodes":[],"links":[]}` {
		t.Errorf("empty graph: %s", e.JSON())
	}
}

func TestNodeTitles(t *testing.T) {
	f := Flow{Canvas: `{"nodes":[{"id":7,"title":"Volcano plot"},{"id":"8","title":"PCA"}]}`}
	got := f.NodeTitles()
	if got["7"] != "Volcano plot" || got["8"] != "PCA" {
		t.Errorf("titles: %v", got)
	}
}

func TestFlows(t *testing.T) {
	st := open(t)
	id, err := st.CreateFlow(" ")
	if err != nil {
		t.Fatal(err)
	}
	f, err := st.FlowByID(id)
	if err != nil || f.Name != "Untitled flow" || f.Hash == "" {
		t.Fatalf("new flow: %+v %v", f, err)
	}
	g, _ := ParseFlowGraph([]byte(`{"nodes":[{"id":"1","type":"m.plot","params":{"n":3}}],"links":[]}`))
	h1, err := st.SaveFlowGraph(id, g, `{"nodes":[{"id":1,"title":"Plot","pos":[0,0]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	// Moving a node changes the canvas, not the hash.
	h2, _ := st.SaveFlowGraph(id, g, `{"nodes":[{"id":1,"title":"Plot","pos":[50,90]}]}`)
	if h1 != h2 {
		t.Error("moving a node changed the hash")
	}

	v1, err := st.FreezeFlow(id)
	if err != nil || v1 != 1 {
		t.Fatalf("freeze: %d %v", v1, err)
	}
	if again, _ := st.FreezeFlow(id); again != 1 {
		t.Errorf("freezing an unchanged flow made version %d", again)
	}
	g.Nodes[0].Params["n"] = 4
	if _, err := st.SaveFlowGraph(id, g, ""); err != nil {
		t.Fatal(err)
	}
	if v2, _ := st.FreezeFlow(id); v2 != 2 {
		t.Errorf("second version: %d", v2)
	}
	if n, _ := st.LatestFlowVersion(id); n != 2 {
		t.Errorf("latest version: %d", n)
	}
	ver, err := st.FlowVersion(id, 1)
	if err != nil || ver.Hash != h1 {
		t.Errorf("version 1: %+v %v", ver, err)
	}

	if _, err := st.FlowFigure(id, 0, "1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no figure yet: %v", err)
	}
	fig := FlowFigure{FlowID: id, Version: 0, Node: "1", Hash: h1, NodeKey: "k1", PNG: []byte("png1")}
	if err := st.SaveFlowFigure(fig); err != nil {
		t.Fatal(err)
	}
	fig.NodeKey, fig.PNG = "k2", []byte("png2")
	if err := st.SaveFlowFigure(fig); err != nil {
		t.Fatal(err)
	}
	if got, err := st.FlowFigure(id, 0, "1"); err != nil || got.NodeKey != "k2" || string(got.PNG) != "png2" {
		t.Errorf("figure replaced: %+v %v", got, err)
	}

	doc, _ := st.CreateDocument("Results")
	st.SaveDocument(Document{ID: doc, Title: "Results", Body: "See ![PCA](/fig/" + strconv.FormatInt(id, 10) + "@1/1.png)."})
	other, _ := st.CreateDocument("Other")
	st.SaveDocument(Document{ID: other, Title: "Other", Body: "![x](/fig/" + strconv.FormatInt(id, 10) + "9/1.png)"})
	docs, err := st.DocumentsUsingFlow(id)
	if err != nil || len(docs) != 1 || docs[0].ID != doc {
		t.Errorf("documents using the flow: %+v %v", docs, err)
	}

	if err := st.DeleteFlow(id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.FlowFigure(id, 0, "1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("figures should go with the flow: %v", err)
	}
	if _, err := st.FlowVersion(id, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("versions should go with the flow: %v", err)
	}
}
