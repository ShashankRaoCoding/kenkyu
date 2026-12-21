package ui

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/images"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/server"
)

// imageHandlers keeps drafts' pictures: the editor uploads one and writes
// ![name](/images/12) into the Markdown.
type imageHandlers struct{ *view }

func (h imageHandlers) routes(s *server.Server) {
	h.handle(s, "POST /images", h.upload)
	h.handle(s, "GET /images/{id}", withID(h.serve))
}

func (h imageHandlers) upload(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, images.MaxBytes+1<<20)
	name, data, err := readFile(r, "image", images.MaxBytes+1)
	if errors.As(err, new(*http.MaxBytesError)) {
		return images.ErrTooLarge
	}
	if errors.Is(err, errNoFile) {
		return problem.New(problem.Invalid, "no image in the upload")
	}
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	id, err := images.Add(h.st, name, http.DetectContentType(data), data)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"id": id, "url": fmt.Sprintf("/images/%d", id), "name": name})
}

func (h imageHandlers) serve(w http.ResponseWriter, r *http.Request, id int64) error {
	im, err := h.st.ImageByID(id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", im.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", forever) // images are never changed once stored
	w.Write(im.Data)
	return nil
}

// forever lets the browser keep what will never change.
const forever = "private, max-age=31536000, immutable"
