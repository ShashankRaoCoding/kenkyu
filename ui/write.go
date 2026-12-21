package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/check"
	"github.com/ShashankRaoCoding/kenrei/docx"
	"github.com/ShashankRaoCoding/kenrei/pdf"
	"github.com/ShashankRaoCoding/kenrei/seed"
	"github.com/ShashankRaoCoding/kenrei/store"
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

// importDocument turns an uploaded .docx into a new draft. Citations whose
// papers are in the library become [@key]; the rest keep their text.
func (u *UI) importDocument(w http.ResponseWriter, r *http.Request) {
	f, hdr, err := r.FormFile("docx")
	if err != nil {
		redirect(w, r, withFlash("/write", "Choose a Word (.docx) file to import."))
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		u.fail(w, err)
		return
	}
	papers, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	m := seed.NewMatcher(papers)
	md, rep, err := docx.ToMarkdown(bytes.NewReader(b), int64(len(b)), func(it docx.Item) (string, bool) {
		p, _, ok := m.Match(it)
		return p.Citekey, ok
	})
	if err != nil {
		redirect(w, r, withFlash("/write", hdr.Filename+" could not be read as a Word document: "+err.Error()))
		return
	}
	title := rep.Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename))
	}
	id, err := u.st.CreateDocument(title)
	if err != nil {
		u.fail(w, err)
		return
	}
	if err := u.st.SaveDocument(store.Document{ID: id, Title: title, Body: md}); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash(fmt.Sprintf("/write/%d", id), importSummary(hdr.Filename, rep)))
}

func importSummary(file string, rep docx.MarkdownReport) string {
	if rep.Citations == 0 {
		return "Imported " + file + ". It had no citations kenrei could read."
	}
	msg := fmt.Sprintf("Imported %s: %d of %d citations linked to the library.", file, rep.Linked, rep.Citations)
	if n := len(rep.Kept); n > 0 {
		shown := rep.Kept
		if n > 4 {
			shown = shown[:4]
		}
		msg += " Kept as typed text, since a cited paper is not in the library: " + strings.Join(shown, "; ")
		if n > 4 {
			msg += fmt.Sprintf(" and %d more", n-4)
		}
		msg += "."
	}
	return msg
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
	// Full addresses, so Pandoc can fetch the pictures while kenrei runs.
	body = strings.ReplaceAll(body, "](/images/", "](http://"+r.Host+"/images/")
	body = strings.ReplaceAll(body, "](/fig/", "](http://"+r.Host+"/fig/")
	fmt.Fprint(w, body)
}

// downloadDocxDocument exports the current Markdown draft as a Word .docx
// file. It is generated locally so downloading a document needs no Pandoc,
// network service or additional application dependency.
func (u *UI) downloadDocxDocument(w http.ResponseWriter, r *http.Request) {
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
	body := d.Body
	if !strings.HasPrefix(strings.TrimSpace(body), "#") {
		body = "# " + d.Title + "\n\n" + body
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name+".docx"))
	papers, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	refs := make([]docx.Reference, 0, len(papers))
	for _, p := range papers {
		refs = append(refs, docx.Reference{Key: p.Citekey, Authors: p.Authors, Year: p.Year, Title: p.Title, Venue: p.Venue, DOI: p.DOI})
	}
	if err := docx.WriteDocx(w, d.Title, body, refs...); err != nil {
		u.fail(w, err)
	}
}

// downloadPdfDocument exports the current draft as a read-only PDF.
func (u *UI) downloadPdfDocument(w http.ResponseWriter, r *http.Request) {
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
	body := d.Body
	if !strings.HasPrefix(strings.TrimSpace(body), "#") {
		body = "# " + d.Title + "\n\n" + body
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name+".pdf"))
	papers, err := u.st.Papers("", 0)
	if err != nil {
		u.fail(w, err)
		return
	}
	refs := make([]pdf.Reference, 0, len(papers))
	for _, p := range papers {
		refs = append(refs, pdf.Reference{Key: p.Citekey, Authors: p.Authors, Year: p.Year, Title: p.Title, Venue: p.Venue, DOI: p.DOI})
	}
	if err := pdf.WritePDF(w, d.Title, body, refs...); err != nil {
		u.fail(w, err)
	}
}

// suggest returns claims matching the sentence being written, with a Cite
// button for each paper.
func (u *UI) suggest(w http.ResponseWriter, r *http.Request) {
	u.partial(w, "document", "suggestions", u.runSearch(r.FormValue("q")))
}

// checkSentences runs the argument checks (package check) on the cited
// sentences the editor sends, and answers with one list of diagnostics per
// sentence, in order.
func (u *UI) checkSentences(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Sentences []check.Sentence `json:"sentences"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.Sentences) > 5000 {
		http.Error(w, "too many sentences", http.StatusRequestEntityTooLarge)
		return
	}
	out := make([][]check.Diagnostic, len(req.Sentences))
	for i, s := range req.Sentences {
		ds, err := check.Check(u.st, s)
		if err != nil {
			u.fail(w, err)
			return
		}
		if ds == nil {
			ds = []check.Diagnostic{}
		}
		out[i] = ds
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"results": out})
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
