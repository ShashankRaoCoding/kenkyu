// Package docx pulls cited sentences out of a Word document.
//
// It understands three kinds of citation:
//   - Mendeley Desktop / Zotero field codes (ADDIN CSL_CITATION {json})
//   - Mendeley Cite content controls (tag MENDELEY_CITATION_v3_<base64 json>)
//   - plain typed author-year text such as (Smith et al., 2020; Doe, 2019)
//
// Numeric citations typed as plain text ([12]) are recognised but carry no
// paper information, so they are reported rather than matched.
package docx

import (
	"archive/zip"
	"fmt"
	"io"
)

// Item is one cited work, as much as the document tells us about it.
type Item struct {
	DOI    string
	Title  string
	Family string // first author's family name
	Year   string
}

// Citation is one in-text citation, possibly citing several works.
type Citation struct {
	Text   string // as it appears in the document, e.g. "(Smith et al., 2020)"
	Items  []Item
	Source string // "field", "content-control", "text" or "numeric"
}

// Sentence is a sentence that carries at least one citation.
type Sentence struct {
	Paragraph int    // 1-based paragraph number in the body
	Original  string // the sentence with its citations
	Claim     string // the sentence with citations removed
	Citations []Citation
}

// ExtractFile opens a .docx and returns its cited sentences.
func ExtractFile(path string) ([]Sentence, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("%s is not a .docx (zip) file: %w", path, err)
	}
	defer zr.Close()
	return extractZip(&zr.Reader)
}

// Extract reads a .docx from r.
func Extract(r io.ReaderAt, size int64) ([]Sentence, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("not a .docx (zip) file: %w", err)
	}
	return extractZip(zr)
}

func extractZip(zr *zip.Reader) ([]Sentence, error) {
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		paras, err := paragraphs(rc)
		if err != nil {
			return nil, err
		}
		var out []Sentence
		for i, p := range paras {
			out = append(out, sentences(i+1, p.segs)...)
		}
		return out, nil
	}
	return nil, fmt.Errorf("word/document.xml not found")
}
