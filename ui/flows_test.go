package ui

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/app/figures"
	"github.com/ShashankRaoCoding/kenrei/flow"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// flowServer is kenrei with Flow on: the installed kenryu, on a free
// port, with the node functions in testdata/flownodes.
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
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	nodes, _ := filepath.Abs(filepath.Join("testdata", "flownodes"))
	rt := &flow.Runtime{Nodes: nodes, Port: port}
	t.Cleanup(rt.Stop)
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
 {"id":"1","type":"plots.points","params":{"n":50}},
 {"id":"2","type":"plots.centre","params":{}},
 {"id":"3","type":"plots.scatter","params":{}}],
 "links":[{"from":"1","out":0,"to":"2","input":"x"},{"from":"2","out":0,"to":"3","input":"x"}]},
 "canvas":{"nodes":[{"id":1},{"id":2,"title":"Centred"},{"id":3}]}}`

func TestFlowFigures(t *testing.T) {
	ts, st := flowServer(t)
	id, _ := st.CreateFlow("QC")
	res, err := http.Post(ts.URL+"/flows/1/graph", "application/json", strings.NewReader(demoGraph))
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("saving the graph: %v %v", res.StatusCode, err)
	}

	var s figures.Status
	getJSON(t, ts.URL+"/fig/1/3.json", &s)
	if s.Flow != id || s.Name != "QC" || s.Title != "Scatter" || s.Version != 0 || s.Missing != "" || s.Drawn != "" {
		t.Errorf("status before drawing: %+v", s)
	}
	getJSON(t, ts.URL+"/fig/1/2.json", &s)
	if s.Title != "Centred" {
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

	// Drawing needs kenryu installed, with numpy and matplotlib.
	if _, err := (&flow.Runtime{}).Start(); errors.Is(err, flow.ErrNotInstalled) {
		t.Skip("kenryu is not installed: not drawing figures")
	}
	if py, err := exec.LookPath("python3"); err != nil || exec.Command(py, "-c", "import numpy, matplotlib").Run() != nil {
		t.Skip("no numpy and matplotlib: not drawing figures")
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
		t.Errorf("an array is not a figure: %d", res.StatusCode)
	}
	getJSON(t, ts.URL+"/fig/1/2.json", &s)
	if !strings.Contains(s.Error, "not a figure") {
		t.Errorf("why a table can't be drawn: %+v", s)
	}

	// Pin, then change the flow: the pinned figure stays, the other follows.
	var pin struct{ Version int }
	res, _ = http.Post(ts.URL+"/flows/1/freeze", "application/x-www-form-urlencoded", strings.NewReader("node=3"))
	json.NewDecoder(res.Body).Decode(&pin)
	if pin.Version != 1 {
		t.Fatalf("pinned version %d", pin.Version)
	}
	changed := strings.Replace(demoGraph, `"n":50`, `"n":80`, 1)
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
