package flow

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httputil"
	"strings"
)

// Proxy serves kenryu's canvas and API under prefix (such as "/kenryu"),
// starting kenryu if needed.
func (r *Runtime) Proxy(prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		base, err := r.Start()
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Flow could not start</title>
<body style="font:14px/1.5 system-ui,sans-serif;padding:1.5rem;max-width:46rem;color:#2b2925;background:#fbf9f4">
<h3 style="margin-top:0">Flow could not start</h3><pre style="white-space:pre-wrap;background:#f2ede3;padding:.75rem;border-radius:4px">%s</pre>
<p>Flow runs your Python functions with kenryu, installed on this machine, on port %d. Your node functions live in <code>%s</code>.</p></body>`,
				html.EscapeString(err.Error()), r.port(), html.EscapeString(r.Folder()))
			return
		}
		p := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(base)
				pr.Out.URL.Path = "/" + strings.TrimPrefix(strings.TrimPrefix(pr.In.URL.Path, prefix), "/")
				pr.Out.URL.RawPath = ""
				pr.Out.Host = base.Host
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				http.Error(w, "kenryu is not answering: "+err.Error(), http.StatusBadGateway)
			},
		}
		p.ServeHTTP(w, req)
	})
}
