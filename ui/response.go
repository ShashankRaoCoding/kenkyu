package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Writing answers. Each returns a nil error so a handler can end with
// "return redirect(...)".

func writeJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
	return nil
}

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// download sends data as a file to save.
func download(w http.ResponseWriter, contentType, filename string, data []byte) error {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Write(data)
	return nil
}

// notModified sets the ETag and answers 304 if the browser already has it.
func notModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") != etag {
		return false
	}
	w.WriteHeader(http.StatusNotModified)
	return true
}

// redirect works for plain forms and for htmx requests.
func redirect(w http.ResponseWriter, r *http.Request, to string) error {
	if isPartial(r) {
		w.Header().Set("HX-Redirect", to)
		return noContent(w)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}

// redirectWith redirects and shows a message on the page it lands on.
func redirectWith(w http.ResponseWriter, r *http.Request, to, format string, args ...any) error {
	sep := "?"
	if strings.Contains(to, "?") {
		sep = "&"
	}
	return redirect(w, r, to+sep+"flash="+url.QueryEscape(fmt.Sprintf(format, args...)))
}
