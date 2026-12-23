package ui

import (
	"errors"
	"net/http"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// handler is a handler that can fail. It returns an error only if it has
// written nothing yet, and handle answers with that error.
type handler func(w http.ResponseWriter, r *http.Request) error

// handle registers h for a method and path pattern.
func (v *view) handle(s *server.Server, pattern string, h handler) {
	s.Handle(pattern, func(w http.ResponseWriter, r *http.Request) {
		if v.held(r) {
			http.Redirect(w, r, setupURL(r.URL.RequestURI()), http.StatusSeeOther)
			return
		}
		if err := h(w, r); err != nil {
			v.fail(w, err)
		}
	})
}

// withID is a handler for a path with an {id} in it.
func withID(h func(w http.ResponseWriter, r *http.Request, id int64) error) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		return h(w, r, id)
	}
}

// statuses are the HTTP answers to problems with a request.
var statuses = map[problem.Kind]int{
	problem.Invalid:     http.StatusBadRequest,
	problem.NotReady:    http.StatusConflict,
	problem.NotFound:    http.StatusNotFound,
	problem.TooLarge:    http.StatusRequestEntityTooLarge,
	problem.Unsupported: http.StatusUnsupportedMediaType,
	problem.Undrawable:  http.StatusUnprocessableEntity,
	problem.Unavailable: http.StatusServiceUnavailable,
}

// fail answers with err. Only errors that are not the request's own fault
// go in the log.
func (v *view) fail(w http.ResponseWriter, err error) {
	if code, ok := statuses[problem.KindOf(err)]; ok {
		http.Error(w, err.Error(), code)
		return
	}
	code := http.StatusInternalServerError
	if errors.Is(err, store.ErrNotFound) {
		code = http.StatusNotFound
	}
	v.log.Printf("error: %v", err)
	http.Error(w, err.Error(), code)
}
