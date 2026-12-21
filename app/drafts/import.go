// Package drafts is what kenrei does with the documents on the Write page:
// importing them from Word, exporting them, and checking their arguments.
package drafts

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/docx"
	"github.com/ShashankRaoCoding/kenrei/seed"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// keptShown is how many unmatched citations the import summary spells out.
const keptShown = 4

// ImportDocx turns a Word document into a new draft and returns its id and
// a sentence on how it went. Citations whose papers are in the library
// become [@key]; the rest keep their text.
func ImportDocx(st *store.Store, filename string, data []byte) (id int64, summary string, err error) {
	papers, err := st.Papers("", 0)
	if err != nil {
		return 0, "", err
	}
	m := seed.NewMatcher(papers)
	md, rep, err := docx.ToMarkdown(bytes.NewReader(data), int64(len(data)), func(it docx.Item) (string, bool) {
		p, _, ok := m.Match(it)
		return p.Citekey, ok
	})
	if err != nil {
		return 0, "", problem.New(problem.Invalid, "%s could not be read as a Word document: %v", filename, err)
	}
	title := rep.Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	id, err = st.CreateDocument(title)
	if err != nil {
		return 0, "", err
	}
	if err := st.SaveDocument(store.Document{ID: id, Title: title, Body: md}); err != nil {
		return 0, "", err
	}
	return id, importSummary(filename, rep), nil
}

func importSummary(file string, rep docx.MarkdownReport) string {
	if rep.Citations == 0 {
		return "Imported " + file + ". It had no citations kenrei could read."
	}
	msg := fmt.Sprintf("Imported %s: %d of %d citations linked to the library.", file, rep.Linked, rep.Citations)
	n := len(rep.Kept)
	if n == 0 {
		return msg
	}
	msg += " Kept as typed text, since a cited paper is not in the library: " + strings.Join(rep.Kept[:min(n, keptShown)], "; ")
	if n > keptShown {
		msg += fmt.Sprintf(" and %d more", n-keptShown)
	}
	return msg + "."
}
