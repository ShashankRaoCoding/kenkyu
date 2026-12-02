package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenkyu/store"
)

// The Write page: a Markdown editor (ui/editor, bundled as static/editor.js)
// with Pandoc-style citations, [@Smith2020], and live claim suggestions for
// the sentence being written.

type writeListData struct {
	Docs []store.Document
}

func (u *UI) writeList(w http.ResponseWriter, r *http.Request) {
	docs, err := u.st.Documents()
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, r, "write", "write", "Write", writeListData{Docs: docs})
}

func (u *UI) createDocument(w http.ResponseWriter, r *http.Request) {
	id, err := u.st.CreateDocument(r.FormValue("title"))
	if err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/write/%d", id))
}

// docJSON is what the editor page script reads.
type docJSON struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type documentData struct {
	Doc  store.Document
	JSON docJSON
}

func (u *UI) documentPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	d, err := u.st.DocumentByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, r, "document", "write", d.Title, documentData{Doc: d, JSON: docJSON{ID: d.ID, Title: d.Title, Body: d.Body}})
}

// saveDocument is called by the editor's autosave (fetch, or sendBeacon
// when the tab closes).
func (u *UI) saveDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.SaveDocument(store.Document{ID: id, Title: r.FormValue("title"), Body: r.FormValue("body")}); err != nil {
		u.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (u *UI) deleteDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.DeleteDocument(id); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash("/write", "Document deleted."))
}

var unsafeFilename = regexp.MustCompile(`[^\w\- ]+`)

func (u *UI) downloadDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	d, err := u.st.DocumentByID(id)
	if err != nil {
		u.fail(w, err)
		return
	}
	name := strings.TrimSpace(unsafeFilename.ReplaceAllString(d.Title, ""))
	if name == "" {
		name = "document"
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name+".md"))
	body := d.Body
	if !strings.HasPrefix(strings.TrimSpace(body), "#") {
		body = "# " + d.Title + "\n\n" + body
	}
	fmt.Fprint(w, body)
}

// suggest returns claims matching the sentence being written, with a Cite
// button for each paper.
func (u *UI) suggest(w http.ResponseWriter, r *http.Request) {
	u.partial(w, "document", "suggestions", u.runSearch(r.FormValue("q")))
}

// paperJSON is one paper as the editor sees it: for citation labels,
// citekey completion and the reference list.
type paperJSON struct {
	Key     string `json:"key"`
	ID      int64  `json:"id"`
	Authors string `json:"authors"`
	Year    string `json:"year"`
	Title   string `json:"title"`
	Venue   string `json:"venue"`
	DOI     string `json:"doi"`
}

func (u *UI) papersJSON(w http.ResponseWriter, r *http.Request) {
	ps, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	out := make([]paperJSON, 0, len(ps))
	for _, p := range ps {
		out = append(out, paperJSON{Key: p.Citekey, ID: p.ID, Authors: p.Authors, Year: p.Year, Title: p.Title, Venue: p.Venue, DOI: p.DOI})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}
