package drafts

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/app/papers"
	"github.com/ShashankRaoCoding/kenrei/docx"
	"github.com/ShashankRaoCoding/kenrei/pdf"
	"github.com/ShashankRaoCoding/kenrei/store"
)

var unsafeFilename = regexp.MustCompile(`[^\w\- ]+`)

// FileName makes a draft's title safe for a file name, without extension.
func FileName(title string) string {
	name := strings.TrimSpace(unsafeFilename.ReplaceAllString(title, ""))
	if name == "" {
		return "document"
	}
	return name
}

// Markdown exports a draft as Markdown. Pictures and figures get full
// addresses under base (such as "http://127.0.0.1:8406"), so Pandoc can
// fetch them while kenrei runs.
func Markdown(d store.Document, base string) string {
	body := titled(d)
	body = strings.ReplaceAll(body, "](/images/", "]("+base+"/images/")
	return strings.ReplaceAll(body, "](/fig/", "]("+base+"/fig/")
}

// Docx exports a draft as a Word document. It is generated locally, so it
// needs no Pandoc, network service or other application.
func Docx(st *store.Store, d store.Document) ([]byte, error) {
	refs, err := papers.Refs(st)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = docx.WriteDocx(&buf, d.Title, titled(d), refs...)
	return buf.Bytes(), err
}

// PDF exports a draft as a read-only PDF.
func PDF(st *store.Store, d store.Document) ([]byte, error) {
	refs, err := papers.Refs(st)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = pdf.WritePDF(&buf, d.Title, titled(d), refs...)
	return buf.Bytes(), err
}

// titled is the draft's body, under its title unless it starts with a
// heading of its own.
func titled(d store.Document) string {
	if strings.HasPrefix(strings.TrimSpace(d.Body), "#") {
		return d.Body
	}
	return "# " + d.Title + "\n\n" + d.Body
}
