package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Reading requests.

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// trimmed is a form value without the spaces around it.
func trimmed(r *http.Request, field string) string { return strings.TrimSpace(r.FormValue(field)) }

// isPartial reports whether htmx wants part of a page rather than all of it.
func isPartial(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true"
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// readJSON decodes a JSON body of at most max bytes into v.
func readJSON(r *http.Request, max int64, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, max)).Decode(v); err != nil {
		return problem.New(problem.Invalid, "bad request: %v", err)
	}
	return nil
}

// errNoFile means the form came without the file it needs.
var errNoFile = errors.New("no file in the upload")

// readFile reads an uploaded file, up to max bytes of it. When it is missing
// or cannot be parsed the error is errNoFile, wrapped with the reason.
func readFile(r *http.Request, field string, max int64) (name string, data []byte, err error) {
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return "", nil, errors.Join(errNoFile, err)
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, max))
	return hdr.Filename, data, err
}
