package ui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// deckServer is kenrei without Flow, with two papers in the library.
func deckServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, p := range []store.Paper{
		{Citekey: "Smith2020", Authors: "Smith, John Adam", Year: "2020", Title: "Gene networks", Venue: "Genome Biology"},
		{Citekey: "Doe2019", Authors: "Doe, Ann; Roe, Bea", Year: "2019", Title: "A study", Venue: "Nature"},
	} {
		if _, err := st.UpsertPaper(p); err != nil {
			t.Fatal(err)
		}
	}
	u, err := New(st, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	s := &server.Server{Mux: http.NewServeMux()}
	u.Routes(s)
	ts := httptest.NewServer(s.Mux)
	t.Cleanup(ts.Close)
	return ts, st
}

// noFollow answers redirects instead of following them.
var noFollow = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func post(t *testing.T, u, ctype string, body io.Reader) *http.Response {
	t.Helper()
	res, err := noFollow.Post(u, ctype, body)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func form(t *testing.T, u string, v url.Values) *http.Response {
	return post(t, u, "application/x-www-form-urlencoded", strings.NewReader(v.Encode()))
}

func TestDeckFromDraft(t *testing.T) {
	ts, st := deckServer(t)
	doc, _ := st.CreateDocument("Gene networks")
	if err := st.SaveDocument(store.Document{ID: doc, Title: "Gene networks", Body: "# Gene networks\n\nIntro text.\n\n## Background\n\nNetworks regulate cells [@Smith2020]. This has no citation. Others disagree [@Doe2019; @Smith2020].\n\n![Volcano](/fig/3/7.png)\n\n```\n## not a heading [@Smith2020]\n```\n\n## Methods\n\nNothing cited here.\n"}); err != nil {
		t.Fatal(err)
	}

	res := form(t, ts.URL+"/decks", url.Values{"from": {itoa(doc)}})
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(res.Header.Get("Location"), "/decks/") {
		t.Fatalf("create: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	decks, _ := st.Decks()
	if len(decks) != 1 {
		t.Fatalf("decks: %+v", decks)
	}
	decks[0], _ = st.DeckByID(decks[0].ID)
	if decks[0].Title != "Gene networks" || decks[0].DocumentID != doc {
		t.Fatalf("deck: %+v", decks[0])
	}
	var scene struct {
		Slides []struct {
			Objects []struct{ ID, Text string } `json:"objects"`
		} `json:"slides"`
	}
	if err := json.Unmarshal([]byte(decks[0].Scene), &scene); err != nil {
		t.Fatal(err)
	}
	// A title slide, then Background and Methods; the H1 that repeats the
	// title and the heading inside the code block are not slides.
	var titles []string
	for _, s := range scene.Slides {
		titles = append(titles, s.Objects[0].Text)
	}
	if strings.Join(titles, "|") != "Gene networks|Background|Methods" {
		t.Errorf("slide titles: %q", titles)
	}

	var draft struct {
		Sections []draftSection `json:"sections"`
	}
	getJSON(t, ts.URL+"/decks/"+itoa(decks[0].ID)+"/draft", &draft)
	var got []string
	for _, s := range draft.Sections {
		for _, it := range s.Items {
			got = append(got, s.Heading+": "+it.Kind+": "+it.Text)
		}
	}
	want := []string{
		"Background: sentence: Networks regulate cells [@Smith2020].",
		"Background: sentence: Others disagree [@Doe2019; @Smith2020].",
		"Background: figure: Volcano",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("draft items:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The deck page and the presenter both carry the scene.
	for _, p := range []string{"", "/present"} {
		r, err := http.Get(ts.URL + "/decks/" + itoa(decks[0].ID) + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 || !strings.Contains(string(b), "deck-boot") || !strings.Contains(string(b), "Background") {
			t.Errorf("GET %q: %d", p, r.StatusCode)
		}
	}
}

func TestDeckSceneAndCites(t *testing.T) {
	ts, st := deckServer(t)
	id, _ := st.CreateDeck("Talk", "", 0)
	base := ts.URL + "/decks/" + itoa(id)

	if res := post(t, base+"/scene", "application/json", strings.NewReader(`{"title":"no slides"}`)); res.StatusCode != http.StatusBadRequest {
		t.Errorf("scene without slides: %d", res.StatusCode)
	}
	scene := `{"version":2,"theme":"paper","slides":[{"id":"s1","objects":[{"id":"t","type":"textbox","text":"A [@Smith2020]"}]},{"id":"s2","objects":[]}]}`
	if res := post(t, base+"/scene", "application/json", strings.NewReader(scene)); res.StatusCode != http.StatusNoContent {
		t.Fatalf("save: %d", res.StatusCode)
	}
	d, _ := st.DeckByID(id)
	if strings.Join(d.SlideIDs(), ",") != "s1,s2" {
		t.Errorf("slide ids: %v", d.SlideIDs())
	}

	if res := form(t, base+"/style", url.Values{"style": {"chicago"}}); res.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown style: %d", res.StatusCode)
	}
	if res := form(t, base+"/style", url.Values{"style": {"vancouver"}}); res.StatusCode != http.StatusNoContent {
		t.Errorf("style: %d", res.StatusCode)
	}
	if d, _ := st.DeckByID(id); d.Style != "vancouver" {
		t.Errorf("style kept: %q", d.Style)
	}

	cite := func(style string, groups ...string) (out struct {
		Style   struct{ Numeric bool } `json:"style"`
		InText  []string               `json:"inText"`
		Order   []string               `json:"order"`
		Missing []string               `json:"missing"`
	}) {
		b, _ := json.Marshal(map[string]any{"style": style, "groups": groups})
		res := post(t, ts.URL+"/api/cite", "application/json", bytes.NewReader(b))
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	// Numbers go by first appearance across groups; a missing key is listed.
	v := cite("vancouver", "@Doe2019", "@Smith2020; @Doe2019", "@Nope")
	if !v.Style.Numeric || strings.Join(v.InText, "|") != "[1]|[1,2]|[Nope]" || strings.Join(v.Order, ",") != "Doe2019,Smith2020" || strings.Join(v.Missing, ",") != "Nope" {
		t.Errorf("vancouver: %+v", v)
	}
	a := cite("apa", "@Smith2020; @Doe2019")
	if a.Style.Numeric || a.InText[0] != "(Smith, 2020; Doe & Roe, 2019)" {
		t.Errorf("apa: %+v", a)
	}
}

func pngOf(t *testing.T, c color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 9))
	for y := 0; y < 9; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestDeckFramesAndPDF(t *testing.T) {
	ts, st := deckServer(t)
	id, _ := st.CreateDeck("Talk", `{"slides":[{"id":"s1","objects":[]},{"id":"s2","objects":[]}]}`, 0)
	base := ts.URL + "/decks/" + itoa(id)

	// Before the editor has drawn every slide, the PDF says what to do.
	r, _ := http.Get(base + "/export.pdf")
	r.Body.Close()
	if r.StatusCode != http.StatusConflict {
		t.Errorf("PDF before frames: %d", r.StatusCode)
	}

	send := func(slides []string, frames ...map[string]string) *http.Response {
		b, _ := json.Marshal(map[string]any{"slides": slides, "frames": frames})
		return post(t, base+"/frames", "application/json", bytes.NewReader(b))
	}
	if res := send(nil, map[string]string{"slide": "s1", "hash": "h", "png": "data:image/png;base64,bm90IGEgcG5n"}); res.StatusCode != http.StatusBadRequest {
		t.Errorf("not a PNG: %d", res.StatusCode)
	}
	res := send([]string{"s1", "s2", "gone"},
		map[string]string{"slide": "s1", "hash": "a1", "png": pngOf(t, color.RGBA{200, 50, 40, 255})},
		map[string]string{"slide": "s2", "hash": "b1", "png": pngOf(t, color.RGBA{40, 50, 200, 255})},
		map[string]string{"slide": "gone", "hash": "x", "png": pngOf(t, color.Black)})
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("frames: %d", res.StatusCode)
	}
	// Slides that are no longer in the deck are forgotten.
	send([]string{"s1", "s2"})
	var hashes map[string]string
	getJSON(t, base+"/frames", &hashes)
	if len(hashes) != 2 || hashes["s1"] != "a1" || hashes["s2"] != "b1" {
		t.Errorf("hashes: %v", hashes)
	}

	r, _ = http.Get(ts.URL + "/deck/" + itoa(id) + "/s2.png")
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || !bytes.HasPrefix(b, []byte("\x89PNG")) || r.Header.Get("ETag") != `"b1"` {
		t.Errorf("frame: %d %q", r.StatusCode, r.Header.Get("ETag"))
	}

	r, _ = http.Get(base + "/export.pdf")
	b, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || !bytes.HasPrefix(b, []byte("%PDF-")) || bytes.Count(b, []byte("/Type /Page ")) != 2 {
		t.Errorf("PDF: %d, %d bytes, %d pages", r.StatusCode, len(b), bytes.Count(b, []byte("/Type /Page ")))
	}
}

func TestImportRyuseiScene(t *testing.T) {
	ts, st := deckServer(t)
	upload := func(name, body string) *http.Response {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		f, _ := w.CreateFormFile("scene", name)
		f.Write([]byte(body))
		w.Close()
		return post(t, ts.URL+"/decks/import", w.FormDataContentType(), &buf)
	}
	if res := upload("scene.json", `{"nope":1}`); res.StatusCode != http.StatusBadRequest {
		t.Errorf("not a scene: %d", res.StatusCode)
	}
	// A version 1 scene, as ryusei saved them: no ids on slides, a background.
	v1 := `{"background":"#0f1115","slides":[{"hold":0.6,"transition":1,"objects":[{"id":"dot","type":"box","x":640,"y":440,"w":80,"h":80,"rot":0,"round":1,"fill":"#7aa2ff","opacity":1}]}]}`
	if res := upload("orbit.json", v1); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("import: %d", res.StatusCode)
	}
	ds, _ := st.Decks()
	if len(ds) != 1 {
		t.Fatalf("imported: %+v", ds)
	}
	d, _ := st.DeckByID(ds[0].ID)
	if d.Title != "orbit" || !strings.Contains(d.Scene, `"dot"`) {
		t.Errorf("imported: %+v", d)
	}
	// The Decks page counts its slides.
	r, _ := http.Get(ts.URL + "/decks")
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(b), "1 slide ") {
		t.Errorf("decks page does not count slides")
	}
}

func TestSentences(t *testing.T) {
	got := sentences(`First claim [@Smith2020, p. 4]. Second one! (Third) starts here. e.g. not a split. 4 cells died.`)
	want := []string{"First claim [@Smith2020, p. 4].", "Second one!", "(Third) starts here. e.g. not a split.", "4 cells died."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q", got)
	}
}
