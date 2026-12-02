package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Guard keeps other websites out of a server that only the local user
// should reach. It stops two attacks a page open in the same browser could
// otherwise make:
//
//   - DNS rebinding: a page on evil.example re-points its own name at
//     127.0.0.1 and then reads kenkyu as if it were same-origin. Such
//     requests arrive with Host: evil.example, so only "localhost" and IP
//     addresses are accepted as Host. Rebinding always needs a domain name,
//     so this still allows --addr on a LAN IP or 0.0.0.0.
//   - Cross-site requests: an HTML form on any site can POST to
//     127.0.0.1:7313/claims/1/delete without JavaScript and without a CORS
//     preflight. Requests that change things (anything but GET, HEAD and
//     OPTIONS) are refused when the browser says they came from another
//     site, by Sec-Fetch-Site or by an Origin that is not this server.
//
// GET stays open across sites, so the "+ kenkyu" bookmarklet can still
// open /papers/new from a journal's page. Requests with neither header
// (curl, scripts) are let through: only browsers carry other sites' pages.
func Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localHost(r.Host) {
			http.Error(w, "kenkyu only answers to localhost or an IP address", http.StatusMisdirectedRequest)
			return
		}
		if !safeMethod(r.Method) && crossSite(r) {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// localHost reports whether a Host header names this machine by
// "localhost" or by an IP address rather than by a domain name.
func localHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	return net.ParseIP(host) != nil
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// crossSite reports whether a browser marked the request as coming from a
// page that is not this server.
func crossSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none": // "none": typed address, bookmark
		return false
	case "same-site", "cross-site":
		return true
	}
	// Older browsers send no Sec-Fetch-Site; fall back to Origin.
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin) // "null" (sandboxed frames, file://) has no host
	if err != nil || u.Host == "" {
		return true
	}
	return !strings.EqualFold(u.Host, r.Host)
}
