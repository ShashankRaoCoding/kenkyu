package ui

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ShashankRaoCoding/kenrei/app/drafts"
	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/check"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// draftHandlers serves the Write page: a Markdown editor (ui/editor, bundled
// as static/editor.js) with Pandoc-style citations, [@Smith2020].
type draftHandlers struct{ *view }

func (h draftHandlers) routes(s *server.Server) {
	h.handle(s, "GET /write", h.list)
	h.handle(s, "POST /write", h.create)
	h.handle(s, "POST /write/import", h.importDocx)
	h.handle(s, "POST /write/check", h.check)
	h.handle(s, "GET /write/{id}", withID(h.page))
	h.handle(s, "POST /write/{id}", withID(h.save))
	h.handle(s, "POST /write/{id}/delete", withID(h.delete))
	h.handle(s, "GET /write/{id}/download", withID(h.markdown))
	h.handle(s, "GET /write/{id}/download.docx", withID(h.docx))
	h.handle(s, "GET /write/{id}/download-docx", withID(h.docx))
	h.handle(s, "GET /write/{id}/download.pdf", withID(h.pdf))
	h.handle(s, "GET /write/{id}/download-pdf", withID(h.pdf))
}

func draftURL(id int64) string { return fmt.Sprintf("/write/%d", id) }

type draftsData struct{ Docs []store.Document }

func (h draftHandlers) list(w http.ResponseWriter, r *http.Request) error {
	docs, err := h.st.Documents()
	if err != nil {
		return err
	}
	return h.render(w, r, "write", "write", "Write", draftsData{Docs: docs})
}

func (h draftHandlers) create(w http.ResponseWriter, r *http.Request) error {
	id, err := h.st.CreateDocument(r.FormValue("title"))
	if err != nil {
		return err
	}
	return redirect(w, r, draftURL(id))
}

const maxDocxBytes = 64 << 20

func (h draftHandlers) importDocx(w http.ResponseWriter, r *http.Request) error {
	name, data, err := readFile(r, "docx", maxDocxBytes)
	if errors.Is(err, errNoFile) {
		return redirectWith(w, r, "/write", "Choose a Word (.docx) file to import.")
	}
	if err != nil {
		return err
	}
	id, summary, err := drafts.ImportDocx(h.st, name, data)
	if problem.KindOf(err) == problem.Invalid {
		return redirectWith(w, r, "/write", "%v", err)
	}
	if err != nil {
		return err
	}
	return redirectWith(w, r, draftURL(id), "%s", summary)
}

type draftData struct {
	Doc  store.Document
	JSON draftJSON
}

// draftJSON is what the editor page script reads.
type draftJSON struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (h draftHandlers) page(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := h.st.DocumentByID(id)
	if err != nil {
		return err
	}
	return h.render(w, r, "document", "write", d.Title, draftData{Doc: d, JSON: draftJSON{ID: d.ID, Title: d.Title, Body: d.Body}})
}

// save is called by the editor's autosave (fetch, or sendBeacon when the tab
// closes).
func (h draftHandlers) save(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.SaveDocument(store.Document{ID: id, Title: r.FormValue("title"), Body: r.FormValue("body")}); err != nil {
		return err
	}
	return noContent(w)
}

func (h draftHandlers) delete(w http.ResponseWriter, r *http.Request, id int64) error {
	if err := h.st.DeleteDocument(id); err != nil {
		return err
	}
	return redirectWith(w, r, "/write", "Document deleted.")
}

const (
	markdownType = "text/markdown; charset=utf-8"
	docxType     = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	pdfType      = "application/pdf"
)

func (h draftHandlers) markdown(w http.ResponseWriter, r *http.Request, id int64) error {
	d, err := h.st.DocumentByID(id)
	if err != nil {
		return err
	}
	return download(w, markdownType, drafts.FileName(d.Title)+".md", []byte(drafts.Markdown(d, "http://"+r.Host)))
}

func (h draftHandlers) docx(w http.ResponseWriter, r *http.Request, id int64) error {
	return h.export(w, id, drafts.Docx, docxType, ".docx")
}

func (h draftHandlers) pdf(w http.ResponseWriter, r *http.Request, id int64) error {
	return h.export(w, id, drafts.PDF, pdfType, ".pdf")
}

func (h draftHandlers) export(w http.ResponseWriter, id int64, to func(*store.Store, store.Document) ([]byte, error), contentType, ext string) error {
	d, err := h.st.DocumentByID(id)
	if err != nil {
		return err
	}
	data, err := to(h.st, d)
	if err != nil {
		return err
	}
	return download(w, contentType, drafts.FileName(d.Title)+ext, data)
}

// check answers the argument checks on the cited sentences the editor sends.
func (h draftHandlers) check(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Sentences []check.Sentence `json:"sentences"`
	}
	if err := readJSON(r, 8<<20, &req); err != nil {
		return err
	}
	results, err := drafts.Check(h.st, req.Sentences)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"results": results})
}
