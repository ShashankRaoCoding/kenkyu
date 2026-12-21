package decks

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// MaxSceneBytes is the largest scene kenrei saves.
const MaxSceneBytes = 20 << 20

// validScene checks that data is a JSON object with a slides list.
func validScene(data []byte) error {
	var s struct {
		Slides []json.RawMessage `json:"slides"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return errors.New("not a scene: " + err.Error())
	}
	if s.Slides == nil {
		return errors.New("not a scene: it has no slides")
	}
	return nil
}

// SaveScene replaces a deck's scene, after checking that it is one.
func SaveScene(st *store.Store, id int64, scene []byte) error {
	if len(scene) > MaxSceneBytes {
		return problem.New(problem.TooLarge, "the deck is too large to save (20 MB at most)")
	}
	if err := validScene(scene); err != nil {
		return problem.From(problem.Invalid, err)
	}
	return st.SaveDeckScene(id, string(scene))
}

// Boot is the JSON the deck editor and the presenter start from, with the
// title of the linked draft ("" when there is none).
func Boot(st *store.Store, d store.Deck) (boot, draft string) {
	draft = draftTitle(st, d)
	scene := json.RawMessage("null")
	if strings.TrimSpace(d.Scene) != "" && json.Valid([]byte(d.Scene)) {
		scene = json.RawMessage(d.Scene)
	}
	b, _ := json.Marshal(map[string]any{
		"id": d.ID, "title": d.Title, "style": d.Style, "documentId": d.DocumentID,
		"document": draft, "scene": scene, "styles": Styles(),
	})
	return string(b), draft
}

const ink, muted = "#2b2925", "#7c766b"

// sceneFromDraft builds a first scene from a draft: a title slide, then one
// slide per heading. Every slide's title has the id "title", so titles glide
// and crossfade from one slide to the next.
func sceneFromDraft(title, md string) map[string]any {
	heading := textbox("title", title, 640, 310, 1040, 60)
	heading["align"] = "center"
	subtitle := textbox("subtitle", "Your name · venue", 640, 430, 900, 28)
	subtitle["font"], subtitle["align"], subtitle["fill"] = "sans", "center", muted

	slides := []map[string]any{slide(1, heading, subtitle)}
	for _, s := range Sections(md) {
		if s.Heading == "" || strings.EqualFold(strings.TrimSpace(s.Heading), strings.TrimSpace(title)) {
			continue
		}
		slides = append(slides, slide(0.8, textbox("title", s.Heading, 640, 90, 1120, 44)))
	}
	return map[string]any{"version": 2, "theme": "paper", "slides": slides}
}

func slide(transition float64, objects ...any) map[string]any {
	return map[string]any{"hold": 1, "transition": transition, "advance": "click", "objects": objects}
}

// textbox is a left-aligned serif text box in the deck's ink colour.
func textbox(id, text string, x, y, w, size float64) map[string]any {
	return map[string]any{
		"id": id, "type": "textbox", "text": text,
		"x": x, "y": y, "w": w, "h": 0, "rot": 0, "ax": 0, "ay": 0, "opacity": 1,
		"size": size, "font": "serif", "align": "left", "fill": ink,
	}
}
