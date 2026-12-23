package stance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// The test binary stands in for tenbin when FAKE_TENBIN is set.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_TENBIN") {
	case "":
		os.Exit(m.Run())
	case "broken":
		fmt.Fprintln(os.Stderr, "no model for you")
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	http.HandleFunc("POST /api/judge", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Pairs [][2]string }
		json.NewDecoder(r.Body).Decode(&in)
		type verdict struct {
			Answer string             `json:"answer"`
			Scores map[string]float64 `json:"scores"`
		}
		out := []verdict{}
		for _, p := range in.Pairs {
			if p[1] == "crash" {
				os.Exit(1)
			}
			out = append(out, verdict{p[0], map[string]float64{p[0]: 0.75}}) // answers with the paper's sentence
		}
		json.NewEncoder(w).Encode(map[string]any{"verdicts": out})
	})
	go http.Serve(ln, nil)
	fmt.Printf("tenbin: ready http://%s/\n", ln.Addr())
	io.Copy(io.Discard, os.Stdin)
}

func fake(t *testing.T, kind string) *Runtime {
	t.Helper()
	exe, err := os.Executable()
	if err != nil || strings.Contains(exe, " ") {
		t.Skip("the test binary's path cannot be used as a command")
	}
	t.Setenv("FAKE_TENBIN", kind)
	r := New(t.TempDir(), nil)
	r.Command = exe
	t.Cleanup(r.Stop)
	return r
}

func waitFor(t *testing.T, r *Runtime, want Stage) Status {
	t.Helper()
	for range 400 {
		if s := r.Status(); s.Stage == want {
			return s
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("still %+v, want %s", r.Status(), want)
	return Status{}
}

func TestJudge(t *testing.T) {
	r := fake(t, "works")
	if _, err := r.Judge(context.Background(), []Pair{{"a", "b"}}); !errors.Is(err, ErrNotReady) {
		t.Errorf("before it starts: %v", err)
	}
	r.Begin()
	if s := waitFor(t, r, Ready); s.Holding() {
		t.Error("pages are held when tenbin is ready")
	}
	got, err := r.Judge(context.Background(), []Pair{{Supports, "x"}, {Neutral, "x"}})
	if err != nil || len(got) != 2 || got[0] != (Verdict{Supports, 0.75}) || got[1].Answer != Neutral {
		t.Errorf("%+v %v", got, err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Judge(gone, []Pair{{Supports, "x"}}); err == nil {
		t.Error("a request nobody is waiting for was answered")
	}
}

func TestStoppingMidSessionDoesNotHoldPages(t *testing.T) {
	r := fake(t, "works")
	r.Begin()
	waitFor(t, r, Ready)
	r.Judge(context.Background(), []Pair{{Supports, "crash"}})
	if s := waitFor(t, r, Failed); s.Holding() {
		t.Error("pages are held after tenbin stopped")
	}
	r.Retry()
	waitFor(t, r, Ready)
}

func TestFailureIsExplained(t *testing.T) {
	r := fake(t, "broken")
	r.Begin()
	if s := waitFor(t, r, Failed); !strings.Contains(s.Err, "no model for you") || s.Reason() != "no model for you" || !s.Holding() {
		t.Errorf("%+v", s)
	}
}

func TestDecliningIsRemembered(t *testing.T) {
	t.Setenv("PATH", "") // no tenbin, whatever this machine has
	t.Setenv("KENREI_TENBIN", "")
	home := t.TempDir()
	r := New(home, nil)
	r.Begin()
	if s := r.Status(); s.Stage != Missing || !s.Holding() {
		t.Fatalf("first start: %+v", s)
	}
	r.Wave()
	r = New(home, nil)
	r.Begin()
	if s := r.Status(); s.Holding() {
		t.Errorf("asked again: %+v", s)
	}
	r.Install() // changing one's mind; there is no Python on this PATH
	if s := waitFor(t, r, Failed); !strings.Contains(s.Err, "Python 3.11") {
		t.Errorf("%+v", s)
	}
}
