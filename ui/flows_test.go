package ui

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenkyu/nagare"
	"github.com/ShashankRaoCoding/kenkyu/server"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

// flowServer is kenkyu with Flow on, its nodes being nagare's RNA-seq demo.
func flowServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := New(st, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, _ := runtime.Caller(0)
	rt := &nagare.Runtime{Nodes: filepath.Join(filepath.Dir(file), "..", "nagare", "examples")}
	t.Cleanup(rt.Stop)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	u.UseFlow(rt)
	s := &server.Server{Mux: http.NewServeMux()}
	u.Routes(s)
	ts := httptest.NewServer(s.Mux)
	t.Cleanup(ts.Close)
	return ts, st
}

func getJSON(t *testing.T, url string, v any) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
}

const demoGraph = `{"graph":{"nodes":[
 {"id":"1","type":"rnaseq.simulate_counts","params":{"n_genes":300}},
 {"id":"2","type":"rnaseq.differential_expression","params":{}},
 {"id":"3","type":"rnaseq.volcano_plot","params":{}}],
 "links":[{"from":"1","out":0,"to":"2","input":"data"},{"from":"2","out":0,"to":"3","input":"de"}]},
 "canvas":{"nodes":[{"id":1},{"id":2,"title":"DE"},{"id":3}]}}`

func TestFlowFigures(t *testing.T) {
	ts, st := flowServer(t)
	id, _ := st.CreateFlow("QC")
	res, err := http.Post(ts.URL+"/flows/1/graph", "application/json", strings.NewReader(demoGraph))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("saving the graph: %v %v", res.StatusCode, err)
	}

	var s figStatus
	getJSON(t, ts.URL+"/fig/1/3.json", &s)
	if s.Flow != id || s.Name != "QC" || s.Title != "Volcano plot" || s.Version != 0 || s.Missing != "" || s.Drawn != "" {
		t.Errorf("status before drawing: %+v", s)
	}
	getJSON(t, ts.URL+"/fig/1/2.json", &s)
	if s.Title != "DE" {
		t.Errorf("a renamed node keeps its title: %+v", s)
	}
	getJSON(t, ts.URL+"/fig/1/9.json", &s)
	if s.Missing != "node" {
		t.Errorf("missing node: %+v", s)
	}
	getJSON(t, ts.URL+"/fig/8/3.json", &s)
	if s.Missing != "flow" {
		t.Errorf("missing flow: %+v", s)
	}
	getJSON(t, ts.URL+"/fig/1@4/3.json", &s)
	if s.Missing != "version" {
		t.Errorf("missing version: %+v", s)
	}
	if res, _ := http.Get(ts.URL + "/fig/1@0/3.png"); res.StatusCode != 404 {
		t.Errorf("version 0 is not a pin: %d", res.StatusCode)
	}

	// Drawing needs Python with the demo's packages.
	py, err := exec.LookPath("python3")
	if err != nil || exec.Command(py, "-c", "import pandas, scipy, matplotlib").Run() != nil {
		t.Skip("no python3 with pandas, scipy and matplotlib: not drawing figures")
	}
	fig := func(path string) []byte {
		t.Helper()
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
			t.Fatalf("%s: %d %s", path, res.StatusCode, b)
		}
		return b
	}
	first := fig("/fig/1/3.png")
	if res, _ := http.Get(ts.URL + "/fig/1/2.png"); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a table is not a figure: %d", res.StatusCode)
	}
	getJSON(t, ts.URL+"/fig/1/2.json", &s)
	if !strings.Contains(s.Error, "table") {
		t.Errorf("why a table can't be drawn: %+v", s)
	}

	// Pin, then change the flow: the pinned figure stays, the other follows.
	var pin struct{ Version int }
	res, _ = http.Post(ts.URL+"/flows/1/freeze", "application/x-www-form-urlencoded", strings.NewReader("node=3"))
	json.NewDecoder(res.Body).Decode(&pin)
	if pin.Version != 1 {
		t.Fatalf("pinned version %d", pin.Version)
	}
	changed := strings.Replace(demoGraph, `"n_genes":300`, `"n_genes":400`, 1)
	http.Post(ts.URL+"/flows/1/graph", "application/json", strings.NewReader(changed))
	getJSON(t, ts.URL+"/fig/1@1/3.json", &s)
	if !s.Changed {
		t.Errorf("pinned figure should know the flow changed: %+v", s)
	}
	if string(fig("/fig/1@1/3.png")) != string(first) {
		t.Error("the pinned figure changed")
	}
	if string(fig("/fig/1/3.png")) == string(first) {
		t.Error("the figure following the flow was not redrawn")
	}
	if docs, _ := st.Flows(); docs[0].Versions != 1 {
		t.Errorf("versions: %+v", docs[0])
	}
}
