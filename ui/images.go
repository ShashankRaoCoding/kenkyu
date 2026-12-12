package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Images for drafts: the editor uploads a pasted, dropped or chosen picture
// here and writes ![name](/images/12) into the Markdown.

const maxImageBytes = 25 << 20

// imageTypes are the formats kensen stores, by sniffed content type. SVG is
// left out: it can carry script, and these are served from kensen's origin.
var imageTypes = map[string]string{
	"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp", "image/bmp": "bmp",
}

func (u *UI) uploadImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+1<<20)
	f, hdr, err := r.FormFile("image")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, fmt.Sprintf("images can be up to %d MB", maxImageBytes>>20), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "no image in the upload", http.StatusBadRequest)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil {
		u.fail(w, err)
		return
	}
	if len(data) > maxImageBytes {
		http.Error(w, fmt.Sprintf("images can be up to %d MB", maxImageBytes>>20), http.StatusRequestEntityTooLarge)
		return
	}
	mime := http.DetectContentType(data)
	if _, ok := imageTypes[mime]; !ok {
		http.Error(w, "kensen keeps PNG, JPEG, GIF, WebP and BMP images", http.StatusUnsupportedMediaType)
		return
	}
	name := strings.TrimSpace(hdr.Filename)
	id, err := u.st.CreateImage(name, mime, data)
	if err != nil {
		u.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": id, "url": fmt.Sprintf("/images/%d", id), "name": name})
}

func (u *UI) serveImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	im, err := u.st.ImageByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", im.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Images are never changed once stored, so the browser can keep them.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(im.Data)
}
