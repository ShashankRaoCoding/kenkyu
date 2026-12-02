// Package testdocx builds small .docx files for tests.
package testdocx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"html"
	"os"
	"strings"
)

// Item describes one cited work for CSL JSON.
type Item struct {
	DOI, Title, Family, Year string
}

func cslJSON(items []Item) string {
	type author struct {
		Family string `json:"family"`
		Given  string `json:"given"`
	}
	var ci []map[string]any
	for i, it := range items {
		ci = append(ci, map[string]any{
			"id": "ITEM-" + string(rune('1'+i)),
			"itemData": map[string]any{
				"DOI":    it.DOI,
				"title":  it.Title,
				"author": []author{{Family: it.Family, Given: "A."}},
				"issued": map[string]any{"date-parts": [][]string{{it.Year}}},
			},
		})
	}
	b, _ := json.Marshal(map[string]any{"citationItems": ci, "properties": map[string]any{"noteIndex": 0}})
	return string(b)
}

// Text is a plain run.
func Text(s string) string {
	return `<w:r><w:t xml:space="preserve">` + html.EscapeString(s) + `</w:t></w:r>`
}

// Field is a Mendeley Desktop style citation field: ADDIN CSL_CITATION.
// The instruction is split over two runs, as Word often does.
func Field(display string, items ...Item) string {
	instr := "ADDIN CSL_CITATION " + cslJSON(items)
	half := len(instr) / 2
	return `<w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
		`<w:r><w:instrText xml:space="preserve">` + html.EscapeString(instr[:half]) + `</w:instrText></w:r>` +
		`<w:r><w:instrText xml:space="preserve">` + html.EscapeString(instr[half:]) + `</w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="separate"/></w:r>` +
		Text(display) +
		`<w:r><w:fldChar w:fldCharType="end"/></w:r>`
}

// ContentControl is a Mendeley Cite (v3) citation.
func ContentControl(display string, items ...Item) string {
	tag := "MENDELEY_CITATION_v3_" + base64.StdEncoding.EncodeToString([]byte(cslJSON(items)))
	return `<w:sdt><w:sdtPr><w:tag w:val="` + tag + `"/></w:sdtPr><w:sdtContent>` + Text(display) + `</w:sdtContent></w:sdt>`
}

// Para wraps runs in a paragraph.
func Para(runs ...string) string { return `<w:p>` + strings.Join(runs, "") + `</w:p>` }

// Build returns a minimal .docx containing the paragraphs.
func Build(paras ...string) []byte {
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
		strings.Join(paras, "") + `</w:body></w:document>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"word/document.xml":   doc,
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

// WriteFile builds and writes a .docx.
func WriteFile(path string, paras ...string) error {
	return os.WriteFile(path, Build(paras...), 0o644)
}
