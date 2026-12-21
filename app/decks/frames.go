package decks

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/pdf"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Frame is one slide's picture as the editor sends it.
type Frame struct {
	Slide string `json:"slide"`
	Hash  string `json:"hash"`
	PNG   string `json:"png"` // base64, with or without its data: prefix
}

// SaveFrames stores the pictures the editor drew for changed slides. When
// slides is not nil, it lists the deck's slides, and the pictures of any
// others are forgotten.
func SaveFrames(st *store.Store, id int64, slides []string, frames []Frame) error {
	if _, err := st.DeckByID(id); err != nil {
		return err
	}
	for _, f := range frames {
		png, err := decodePNG(f.PNG)
		if err != nil {
			return problem.New(problem.Invalid, "slide %s: %v", f.Slide, err)
		}
		if err := st.SaveDeckFrame(store.DeckFrame{DeckID: id, Slide: f.Slide, Hash: f.Hash, PNG: png}); err != nil {
			return err
		}
	}
	if slides == nil {
		return nil
	}
	return st.KeepDeckFrames(id, slides)
}

func decodePNG(b64 string) ([]byte, error) {
	if i := strings.Index(b64, ","); strings.HasPrefix(b64, "data:") && i > 0 {
		b64 = b64[i+1:]
	}
	png, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		return nil, errors.New("not a PNG")
	}
	return png, nil
}

// Picture returns a slide's final look, for thumbnails and for slides shown
// in drafts.
func Picture(st *store.Store, id int64, slide string) (store.DeckFrame, error) {
	f, err := st.DeckFrame(id, slide)
	if errors.Is(err, store.ErrNotFound) {
		return f, problem.New(problem.NotFound, "this slide has not been drawn yet: open the deck once")
	}
	return f, err
}

// A slide page in points: 13.333 × 7.5 inches, the usual 16:9 slide.
const pageWidth, pageHeight = 960, 540

// PDF writes one page per slide, each its final look as the editor last drew
// it. Animations do not survive a PDF; the self-contained HTML export keeps
// them.
func PDF(st *store.Store, d store.Deck) ([]byte, error) {
	var pics [][]byte
	for i, slide := range d.SlideIDs() {
		f, err := st.DeckFrame(d.ID, slide)
		if err != nil {
			return nil, problem.New(problem.NotReady, "slide %d has not been drawn yet: open the deck in the editor, then export again", i+1)
		}
		pics = append(pics, f.PNG)
	}
	if len(pics) == 0 {
		return nil, problem.New(problem.NotReady, "the deck has no slides")
	}
	var buf bytes.Buffer
	err := pdf.WriteImagePages(&buf, d.Title, pics, pageWidth, pageHeight)
	return buf.Bytes(), err
}

// FileName makes a deck's title safe for a file name, without extension.
func FileName(title string) string {
	safe := strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r == '/' || r < 32 {
			return -1
		}
		return r
	}, title)
	if safe = strings.TrimSpace(safe); safe == "" {
		return "deck"
	}
	return safe
}
