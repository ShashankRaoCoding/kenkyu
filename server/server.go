// Package server is Kensen's thin layer over kumo's HTTP server.
package server

import (
	"net/http"

	"github.com/ShashankRaoCoding/kumo"
)

// Server is kumo's HTTP server: Mux, Listener and Logger, plus Handle, URL
// and Start. kumo's Start serves behind its request log and Guard.
type Server = kumo.Server

// New listens on addr. Use "127.0.0.1:0" for any free port. The library
// file is not kumo's business: kensen opens it itself, see store.Open.
func New(addr string) (*Server, error) {
	return kumo.New(addr)
}

// Handle registers a Go 1.22 method/path pattern.
func Handle(s *Server, pattern string, h http.HandlerFunc) {
	s.Handle(pattern, h)
}
