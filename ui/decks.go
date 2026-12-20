package ui

// Decks: presentations that cite papers from the library and animate
// between slides. The browser draws and animates everything (static/deck/);
// these handlers keep the scene, format citations with package cite, keep
// each slide's picture for thumbnails and PDF, and build a first deck from
// a draft.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/cite"
	"github.com/ShashankRaoCoding/kenkyu/pdf"
	"github.com/ShashankRaoCoding/kenkyu/store"
)

const maxSceneBytes = 20 << 20

// ---------- pages ----------

type decksData struct {
	Decks []store.Deck
	Docs  map[int64]string // linked draft titles
}

func (u *UI) decksPage(w http.ResponseWriter, r *http.Request) {
	ds, err := u.st.Decks()
	if err != nil {
		u.fail(w, err)
		return
	}
	// The list leaves scenes out (the sidebar only needs titles); this page
	// counts slides and shows the first one, so it reads each deck whole.
	for i, d := range ds {
		if full, err := u.st.DeckByID(d.ID); err == nil {
			ds[i] = full
		}
	}
	docs := map[int64]string{}
	for _, d := range ds {
		if d.DocumentID != 0 {
			if doc, err := u.st.DocumentByID(d.DocumentID); err == nil {
				docs[d.DocumentID] = doc.Title
			}
		}
	}
	u.render(w, r, "decks", "decks", "Decks", decksData{Decks: ds, Docs: docs})
}

// createDeck starts a deck. With from=<document id> it is built from that
// draft: a title slide, then one slide per heading.
func (u *UI) createDeck(w http.ResponseWriter, r *http.Request) {
	title := r.FormValue("title")
	var docID int64
	scene := ""
	if from := r.FormValue("from"); from != "" {
		if _, err := fmt.Sscan(from, &docID); err != nil {
			http.Error(w, "from must be a document id", http.StatusBadRequest)
			return
		}
		doc, err := u.st.DocumentByID(docID)
		if err != nil {
			u.fail(w, err)
			return
		}
		if strings.TrimSpace(title) == "" {
			title = doc.Title
		}
		b, err := json.Marshal(deckFromDocument(doc.Title, doc.Body))
		if err != nil {
			u.fail(w, err)
			return
		}
		scene = string(b)
	}
	id, err := u.st.CreateDeck(title, scene, docID)
	if err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/decks/%d", id))
}

// importDeck makes a deck from a ryusei scene.json (or a deck's own scene).
// The editor upgrades older scenes when it opens them.
func (u *UI) importDeck(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSceneBytes+1<<20)
	f, hdr, err := r.FormFile("scene")
	if err != nil {
		http.Error(w, "choose a scene.json file to import", http.StatusBadRequest)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSceneBytes+1))
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := validScene(data); err != nil {
		http.Error(w, hdr.Filename+": "+err.Error(), http.StatusBadRequest)
		return
	}
	title := strings.TrimSuffix(hdr.Filename, ".json")
	if title == "scene" || title == "" {
		title = "Imported deck"
	}
	id, err := u.st.CreateDeck(title, string(data), 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/decks/%d", id))
}

type deckPageData struct {
	Deck   store.Deck
	Styles []cite.StyleInfo
	Doc    string // title of the linked draft
	JSON   string // what the editor starts from
}

func (u *UI) deckBoot(d store.Deck) (string, string) {
	doc := ""
	if d.DocumentID != 0 {
		if dd, err := u.st.DocumentByID(d.DocumentID); err == nil {
			doc = dd.Title
		}
	}
	scene := json.RawMessage("null")
	if strings.TrimSpace(d.Scene) != "" && json.Valid([]byte(d.Scene)) {
		scene = json.RawMessage(d.Scene)
	}
	b, _ := json.Marshal(map[string]any{
		"id": d.ID, "title": d.Title, "style": d.Style, "documentId": d.DocumentID,
		"document": doc, "scene": scene, "styles": styleInfos(),
	})
	return doc, string(b)
}

func (u *UI) deckPage(w http.ResponseWriter, r *http.Request) {
	d, ok := u.deck(w, r)
	if !ok {
		return
	}
	doc, boot := u.deckBoot(d)
	u.render(w, r, "deck", "deck", d.Title, deckPageData{Deck: d, Styles: styleInfos(), Doc: doc, JSON: boot})
}

// presentPage shows the deck full screen, with nothing else on the page.
func (u *UI) presentPage(w http.ResponseWriter, r *http.Request) {
	d, ok := u.deck(w, r)
	if !ok {
		return
	}
	_, boot := u.deckBoot(d)
	u.exec(w, "present", "present", deckPageData{Deck: d, JSON: boot})
}

func (u *UI) deck(w http.ResponseWriter, r *http.Request) (store.Deck, bool) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return store.Deck{}, false
	}
	d, err := u.st.DeckByID(id)
	if err != nil {
		u.fail(w, err)
		return d, false
	}
	return d, true
}

func styleInfos() []cite.StyleInfo {
	var out []cite.StyleInfo
	for _, s := range cite.Styles() {
		out = append(out, s.Info())
	}
	return out
}

// ---------- the scene ----------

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

func (u *UI) saveDeckScene(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxSceneBytes+1))
	if err != nil {
		u.fail(w, err)
		return
	}
	if len(data) > maxSceneBytes {
		http.Error(w, "the deck is too large to save (20 MB at most)", http.StatusRequestEntityTooLarge)
		return
	}
	if err := validScene(data); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := u.st.SaveDeckScene(id, string(data)); err != nil {
		u.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (u *UI) renameDeck(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.RenameDeck(id, r.FormValue("title")); err != nil {
		u.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (u *UI) setDeckStyle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	s, ok := cite.Lookup(r.FormValue("style"))
	if !ok {
		http.Error(w, "unknown reference style", http.StatusBadRequest)
		return
	}
	if err := u.st.SetDeckStyle(id, s.Key); err != nil {
		u.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (u *UI) deleteDeck(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.DeleteDeck(id); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, "/decks?flash=Deck+deleted")
}

// ---------- citations ----------

// libraryRefs is every paper in the library, by citekey, for formatting.
func (u *UI) libraryRefs() (map[string]cite.Ref, error) {
	ps, err := u.st.Papers("", 0)
	if err != nil {
		return nil, err
	}
	out := make(map[string]cite.Ref, len(ps))
	for _, p := range ps {
		out[p.Citekey] = cite.Ref{Key: p.Citekey, Authors: p.Authors, Year: p.Year, Title: p.Title, Venue: p.Venue, DOI: p.DOI}
	}
	return out, nil
}

// citeJSON formats citation groups for a page that lays out its own text:
// POST {"style": "vancouver", "groups": ["@Smith2020", "@Doe2019; @Smith2020"]}
// answers cite.Rendered.
func (u *UI) citeJSON(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Style  string   `json:"style"`
		Groups []string `json:"groups"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.Groups) > 20000 {
		http.Error(w, "too many citations", http.StatusRequestEntityTooLarge)
		return
	}
	refs, err := u.libraryRefs()
	if err != nil {
		u.fail(w, err)
		return
	}
	s, _ := cite.Lookup(req.Style)
	writeJSON(w, s.RenderGroups(req.Groups, refs))
}

// ---------- slide pictures ----------

func (u *UI) deckFrameHashes(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	h, err := u.st.DeckFrameHashes(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	writeJSON(w, h)
}

// saveDeckFrames stores the pictures the editor drew for changed slides
// and forgets those of slides that are gone.
// POST {"slides": ["s1", "s2"], "frames": [{"slide": "s2", "hash": "…", "png": "data:image/png;base64,…"}]}
func (u *UI) saveDeckFrames(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if _, err := u.st.DeckByID(id); err != nil {
		u.fail(w, err)
		return
	}
	var req struct {
		Slides []string `json:"slides"`
		Frames []struct {
			Slide string `json:"slide"`
			Hash  string `json:"hash"`
			PNG   string `json:"png"`
		} `json:"frames"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 200<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	for _, f := range req.Frames {
		b64 := f.PNG
		if i := strings.Index(b64, ","); strings.HasPrefix(b64, "data:") && i > 0 {
			b64 = b64[i+1:]
		}
		png, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
			http.Error(w, "slide "+f.Slide+": not a PNG", http.StatusBadRequest)
			return
		}
		if err := u.st.SaveDeckFrame(store.DeckFrame{DeckID: id, Slide: f.Slide, Hash: f.Hash, PNG: png}); err != nil {
			u.fail(w, err)
			return
		}
	}
	if req.Slides != nil {
		if err := u.st.KeepDeckFrames(id, req.Slides); err != nil {
			u.fail(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

var deckFrameFile = regexp.MustCompile(`^([\w-]+)\.png$`)

// deckFramePNG serves /deck/{id}/{slide}.png: a slide's final look, for
// thumbnails and for slides shown in drafts.
func (u *UI) deckFramePNG(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	m := deckFrameFile.FindStringSubmatch(r.PathValue("file"))
	if m == nil {
		http.NotFound(w, r)
		return
	}
	f, err := u.st.DeckFrame(id, m[1])
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "this slide has not been drawn yet: open the deck once", http.StatusNotFound)
			return
		}
		u.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+f.Hash+`"`)
	if r.Header.Get("If-None-Match") == `"`+f.Hash+`"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(f.PNG)
}

// deckPDF writes one page per slide, each its final look as the editor
// last drew it. Animations do not survive a PDF; the self-contained HTML
// export keeps them.
func (u *UI) deckPDF(w http.ResponseWriter, r *http.Request) {
	d, ok := u.deck(w, r)
	if !ok {
		return
	}
	var pics [][]byte
	for i, sl := range d.SlideIDs() {
		f, err := u.st.DeckFrame(d.ID, sl)
		if err != nil {
			http.Error(w, fmt.Sprintf("slide %d has not been drawn yet: open the deck in the editor, then export again", i+1), http.StatusConflict)
			return
		}
		pics = append(pics, f.PNG)
	}
	if len(pics) == 0 {
		http.Error(w, "the deck has no slides", http.StatusConflict)
		return
	}
	var buf bytes.Buffer
	// 13.333 × 7.5 inches, the usual 16:9 slide.
	if err := pdf.WriteImagePages(&buf, d.Title, pics, 960, 540); err != nil {
		u.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, downloadName(d.Title)))
	w.Write(buf.Bytes())
}

// downloadName makes a title safe for a file name.
func downloadName(title string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case r == '"' || r == '\\' || r == '/' || r < 32:
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		return "deck"
	}
	return s
}

// ---------- drafts and decks ----------

// A draft's material for the deck editor's Draft panel: its headings, the
// sentences that cite papers, and its figures.
type draftItem struct {
	Kind string `json:"kind"` // sentence, figure
	Text string `json:"text"` // the sentence with its [@keys], or a figure's alt text
	Src  string `json:"src,omitempty"`
}
type draftSection struct {
	Heading string      `json:"heading"`
	Items   []draftItem `json:"items"`
}

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdImage   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	citeMark  = regexp.MustCompile(`\[-?@`)
)

func (u *UI) deckDraft(w http.ResponseWriter, r *http.Request) {
	d, ok := u.deck(w, r)
	if !ok {
		return
	}
	if d.DocumentID == 0 {
		writeJSON(w, map[string]any{"sections": []draftSection{}})
		return
	}
	doc, err := u.st.DocumentByID(d.DocumentID)
	if err != nil {
		u.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"id": doc.ID, "title": doc.Title, "sections": draftSections(doc.Body)})
}

// draftSections reads a draft's Markdown into sections of cited sentences
// and figures. Code blocks are skipped.
func draftSections(md string) []draftSection {
	out := []draftSection{{Heading: ""}}
	inCode := false
	var para []string
	flush := func() {
		text := strings.Join(para, " ")
		para = nil
		for _, s := range sentences(text) {
			if citeMark.MatchString(s) {
				cur := &out[len(out)-1]
				cur.Items = append(cur.Items, draftItem{Kind: "sentence", Text: s})
			}
		}
	}
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			flush()
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if m := mdHeading.FindStringSubmatch(t); m != nil {
			flush()
			out = append(out, draftSection{Heading: m[2]})
			continue
		}
		if t == "" {
			flush()
			continue
		}
		if ms := mdImage.FindAllStringSubmatch(t, -1); ms != nil {
			flush()
			for _, m := range ms {
				cur := &out[len(out)-1]
				cur.Items = append(cur.Items, draftItem{Kind: "figure", Text: m[1], Src: m[2]})
			}
			t = strings.TrimSpace(mdImage.ReplaceAllString(t, ""))
			if t == "" {
				continue
			}
		}
		t = strings.TrimLeft(t, "-*+>0123456789. ")
		para = append(para, t)
	}
	flush()
	// Drop sections with nothing to offer, except where the heading itself
	// is useful as a slide title.
	keep := out[:0]
	for _, s := range out {
		if s.Heading != "" || len(s.Items) > 0 {
			if s.Items == nil {
				s.Items = []draftItem{}
			}
			keep = append(keep, s)
		}
	}
	return keep
}

// sentences splits text after ., ! or ? followed by a space and a capital
// letter, a digit or an opening bracket, never inside [ ] (citations hold
// full stops, as in "[@Smith2020, p. 4]").
func sentences(text string) []string {
	var out []string
	rs := []rune(text)
	start, depth := 0, 0
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '.', '!', '?':
			if depth == 0 && i+2 < len(rs) && rs[i+1] == ' ' {
				n := rs[i+2]
				if (n >= 'A' && n <= 'Z') || (n >= '0' && n <= '9') || n == '(' || n == '[' || n == '"' {
					out = append(out, strings.TrimSpace(string(rs[start:i+1])))
					start = i + 2
				}
			}
		}
	}
	if s := strings.TrimSpace(string(rs[start:])); s != "" {
		out = append(out, s)
	}
	return out
}

// deckFromDocument builds a first deck from a draft: a title slide, then
// one slide per heading. Every slide's title has the id "title", so titles
// glide and crossfade from one slide to the next.
func deckFromDocument(title, md string) map[string]any {
	const ink, muted = "#2b2925", "#7c766b"
	text := func(id, s string, x, y, w, size float64, font, align, fill string) map[string]any {
		return map[string]any{"id": id, "type": "textbox", "x": x, "y": y, "w": w, "h": 0, "text": s,
			"size": size, "font": font, "align": align, "fill": fill, "rot": 0, "ax": 0, "ay": 0, "opacity": 1}
	}
	slides := []map[string]any{{
		"hold": 1, "transition": 1, "advance": "click",
		"objects": []any{
			text("title", title, 640, 310, 1040, 60, "serif", "center", ink),
			text("subtitle", "Your name · venue", 640, 430, 900, 28, "sans", "center", muted),
		},
	}}
	for _, s := range draftSections(md) {
		if s.Heading == "" || strings.EqualFold(strings.TrimSpace(s.Heading), strings.TrimSpace(title)) {
			continue
		}
		slides = append(slides, map[string]any{
			"hold": 1, "transition": 0.8, "advance": "click",
			"objects": []any{text("title", s.Heading, 640, 90, 1120, 44, "serif", "left", ink)},
		})
	}
	return map[string]any{"version": 2, "theme": "paper", "slides": slides}
}
