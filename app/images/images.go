// Package images keeps the pictures pasted, dropped or chosen in a draft.
package images

import (
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// MaxBytes is the largest picture kenrei keeps.
const MaxBytes = 25 << 20

// ErrTooLarge is a picture over MaxBytes.
var ErrTooLarge = problem.New(problem.TooLarge, "images can be up to %d MB", MaxBytes>>20)

// allowed are the formats kenrei stores. SVG is left out: it can carry
// script, and pictures are served from kenrei's own origin.
var allowed = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/bmp": true,
}

// Add stores a picture and returns its id. mime must be sniffed from data,
// not taken from the uploader's word.
func Add(st *store.Store, name, mime string, data []byte) (int64, error) {
	if len(data) > MaxBytes {
		return 0, ErrTooLarge
	}
	if !allowed[mime] {
		return 0, problem.New(problem.Unsupported, "kenrei keeps PNG, JPEG, GIF, WebP and BMP images")
	}
	return st.CreateImage(name, mime, data)
}
