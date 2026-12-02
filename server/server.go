// Package server is kumo's tiny HTTP server, grown a little: a fixed or
// random local address, Go 1.22 method+path patterns, request logging and
// a clean shutdown on Ctrl-C.
package server

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type Server struct {
	Mux      *http.ServeMux
	Listener net.Listener
	Logger   *log.Logger
}

// New listens on addr. Use "127.0.0.1:0" for a random free port, as kumo did.
func New(addr string) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &Server{
		Mux:      http.NewServeMux(),
		Listener: ln,
		Logger:   log.New(os.Stderr, "", log.LstdFlags),
	}, nil
}

// URL is the address a browser should open.
func (s *Server) URL() string {
	return "http://" + s.Listener.Addr().String()
}

// Handle registers a handler for a pattern such as "GET /claims/{id}".
func (s *Server) Handle(pattern string, h http.HandlerFunc) {
	s.Mux.HandleFunc(pattern, h)
}

// Start serves until SIGINT/SIGTERM, then shuts down gracefully.
func (s *Server) Start() error {
	srv := &http.Server{
		Handler:           s.logRequests(Guard(s.Mux)),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(s.Listener) }()

	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		s.Logger.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Microsecond))
	})
}
