package ui

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/internal/testlib"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// setupServer is kenrei on a machine without tenbin.
func setupServer(t *testing.T) *httptest.Server {
	t.Helper()
	t.Setenv("PATH", "")
	t.Setenv("KENREI_TENBIN", "")
	quiet := log.New(io.Discard, "", 0)
	u, err := New(testlib.Open(t, store.Paper{Citekey: "Smith2020"}), quiet)
	if err != nil {
		t.Fatal(err)
	}
	rt := stance.New(t.TempDir(), quiet)
	rt.Begin()
	u.UseStance(rt)
	s := &server.Server{Mux: http.NewServeMux()}
	u.Routes(s)
	ts := httptest.NewServer(s.Mux)
	t.Cleanup(ts.Close)
	return ts
}

func getPage(t *testing.T, u, accept string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Accept", accept)
	res, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestPagesWaitForSetup(t *testing.T) {
	ts := setupServer(t)
	res, _ := getPage(t, ts.URL+"/papers/new?link=x&y=1", "text/html,*/*")
	if got, want := res.Header.Get("Location"), "/setup?next="+url.QueryEscape("/papers/new?link=x&y=1"); got != want {
		t.Errorf("sent to %q, want %q", got, want)
	}
	if res, _ := getPage(t, ts.URL+"/api/papers", "*/*"); res.StatusCode != 200 {
		t.Errorf("an open document's request got %d", res.StatusCode)
	}
	if _, body := getPage(t, ts.URL+"/setup?next=//evil.example", "text/html"); !strings.Contains(body, "Install tenbin") || strings.Contains(body, "evil") {
		t.Errorf("set-up page: %s", body)
	}

	req, _ := http.NewRequest("POST", ts.URL+"/setup/skip", strings.NewReader("next=/claims/new"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	if res, err := noFollow.Do(req); err != nil || res.Header.Get("HX-Redirect") != "/claims/new" {
		t.Errorf("skip: %v %v", res, err)
	}
	res, body := getPage(t, ts.URL+"/claims/new", "text/html")
	if res.StatusCode != 200 || strings.Contains(body, `name="type"`) {
		t.Errorf("Add claim after skipping: %d, or it still asks for a link type", res.StatusCode)
	}
}
