package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := Guard(ok)

	cases := []struct {
		name    string
		method  string
		host    string
		headers map[string]string
		want    int
	}{
		{"page load", "GET", "127.0.0.1:8406", nil, 200},
		{"localhost", "GET", "localhost:8406", nil, 200},
		{"ipv6 loopback", "GET", "[::1]:8406", nil, 200},
		{"LAN address", "GET", "192.168.1.20:8406", nil, 200},
		{"rebound domain", "GET", "evil.example:8406", nil, 421},
		{"rebound domain POST", "POST", "evil.example:8406", nil, 421},

		{"own form, modern browser", "POST", "127.0.0.1:8406",
			map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://127.0.0.1:8406"}, 200},
		{"own form, Origin only", "POST", "127.0.0.1:8406",
			map[string]string{"Origin": "http://127.0.0.1:8406"}, 200},
		{"curl", "POST", "127.0.0.1:8406", nil, 200},

		{"other site, Sec-Fetch-Site", "POST", "127.0.0.1:8406",
			map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, 403},
		{"other site, Origin only", "POST", "127.0.0.1:8406",
			map[string]string{"Origin": "https://evil.example"}, 403},
		{"other port on localhost", "POST", "127.0.0.1:8406",
			map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://127.0.0.1:8080"}, 403},
		{"null origin", "POST", "127.0.0.1:8406",
			map[string]string{"Origin": "null"}, 403},

		{"bookmarklet from a journal", "GET", "127.0.0.1:8406",
			map[string]string{"Sec-Fetch-Site": "cross-site"}, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, "/papers/new", nil)
			r.Host = c.host
			for k, v := range c.headers {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != c.want {
				t.Errorf("got %d, want %d", w.Code, c.want)
			}
		})
	}
}
