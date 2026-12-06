package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakePip(fail map[string]bool, got *[]string) pipInstaller {
	return func(_ context.Context, python, pkg string, out io.Writer) error {
		*got = append(*got, python+" "+pkg)
		io.WriteString(out, "Collecting "+pkg+"\r\nInstalling "+pkg+"\n")
		if fail[pkg] {
			return errors.New("exit status 1")
		}
		return nil
	}
}

func TestInstallerRunsEveryPlugin(t *testing.T) {
	in := newInstaller()
	var got []string
	in.run(context.Background(), func() (string, error) { return "/v/python", nil }, fakePip(nil, &got))

	want := []string{"/v/python kensen", "/v/python kenryu"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("pip calls = %v, want %v", got, want)
	}
	s := in.snapshot()
	if !s.Done || s.Failed {
		t.Fatalf("done=%v failed=%v", s.Done, s.Failed)
	}
	for _, st := range s.Steps {
		if st.State != stateDone {
			t.Errorf("step %s is %s", st.Name, st.State)
		}
	}
	if !strings.Contains(s.Log, "Collecting kensen") || !strings.Contains(s.Log, "Installing kenryu") {
		t.Errorf("log missing pip output: %q", s.Log)
	}
}

func TestInstallerContinuesAfterFailure(t *testing.T) {
	in := newInstaller()
	var got []string
	in.run(context.Background(), func() (string, error) { return "/v/python", nil },
		fakePip(map[string]bool{"kensen": true}, &got))

	if len(got) != 2 {
		t.Fatalf("kenryu should still be tried, got %v", got)
	}
	s := in.snapshot()
	if !s.Failed || !s.Done {
		t.Fatalf("done=%v failed=%v", s.Done, s.Failed)
	}
	if s.Steps[1].State != stateFailed || s.Steps[2].State != stateDone {
		t.Errorf("states: %+v", s.Steps)
	}
}

func TestInstallerPrepareFailureSkipsPlugins(t *testing.T) {
	in := newInstaller()
	var got []string
	in.run(context.Background(), func() (string, error) { return "", errors.New("no python") }, fakePip(nil, &got))
	if len(got) != 0 {
		t.Fatalf("pip should not run, got %v", got)
	}
	s := in.snapshot()
	if !s.Failed || s.Steps[0].Error != "no python" {
		t.Errorf("status: %+v", s)
	}
}

func TestSetupHandler(t *testing.T) {
	in := newInstaller()
	seen := 0
	h := setupHandler(in, 8123, func() { seen++ })

	do := func(method, host, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	page := do("GET", "127.0.0.1:8123", "/")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "Thanks for choosing kenkyu") ||
		!strings.Contains(page.Body.String(), "kensen") || !strings.Contains(page.Body.String(), "kenryu") {
		t.Errorf("page: %d %q", page.Code, page.Body.String())
	}
	if icon := do("GET", "localhost:8123", "/icon.svg"); icon.Code != 200 || icon.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("icon: %d %s", icon.Code, icon.Header().Get("Content-Type"))
	}
	if w := do("GET", "evil.example:8123", "/status"); w.Code != http.StatusForbidden {
		t.Errorf("foreign host got %d", w.Code)
	}
	if w := do("POST", "127.0.0.1:8123", "/status"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST got %d", w.Code)
	}
	if w := do("GET", "127.0.0.1:8123", "/nope"); w.Code != 404 {
		t.Errorf("unknown path got %d", w.Code)
	}

	var s setupStatus
	w := do("GET", "127.0.0.1:8123", "/status")
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil || s.Done || seen != 0 {
		t.Fatalf("running status: err=%v done=%v seen=%d", err, s.Done, seen)
	}

	var got []string
	in.run(context.Background(), func() (string, error) { return "/p", nil }, fakePip(nil, &got))
	do("GET", "127.0.0.1:8123", "/status")
	if seen != 1 {
		t.Errorf("done-seen callback ran %d times", seen)
	}
}

func TestToolPathUsesInterpreterDir(t *testing.T) {
	if got := ToolPath("/d/venv/bin/python", "kenryu"); !strings.HasSuffix(got, "kenryu") && !strings.HasSuffix(got, "kenryu.exe") {
		t.Errorf("ToolPath = %q", got)
	}
}
