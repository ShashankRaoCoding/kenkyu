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

// Styled is a paragraph in the given paragraph style (a style id).
func Styled(styleID string, runs ...string) string {
	return `<w:p><w:pPr><w:pStyle w:val="` + styleID + `"/></w:pPr>` + strings.Join(runs, "") + `</w:p>`
}

// ListItem is a paragraph in list numID at level ilvl.
func ListItem(numID string, ilvl int, runs ...string) string {
	return `<w:p><w:pPr><w:numPr><w:ilvl w:val="` + string(rune('0'+ilvl)) + `"/><w:numId w:val="` + numID + `"/></w:numPr></w:pPr>` +
		strings.Join(runs, "") + `</w:p>`
}

// Bold and Italic are formatted runs.
func Bold(s string) string {
	return `<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">` + html.EscapeString(s) + `</w:t></w:r>`
}

func Italic(s string) string {
	return `<w:r><w:rPr><w:i/></w:rPr><w:t xml:space="preserve">` + html.EscapeString(s) + `</w:t></w:r>`
}

// Bibliography is a Mendeley Desktop reference list field.
func Bibliography(entries ...string) string {
	var ps []string
	for i, e := range entries {
		var runs string
		if i == 0 {
			runs = `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText>ADDIN Mendeley Bibliography CSL_BIBLIOGRAPHY </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r>`
		}
		runs += Text(e)
		if i == len(entries)-1 {
			runs += `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
		}
		ps = append(ps, Para(runs))
	}
	return strings.Join(ps, "")
}

// Styles is a minimal word/styles.xml: Title, Heading 1-2, List Bullet 2, Quote and a
// character style "Strong", as Word names them.
const Styles = `<?xml version="1.0" encoding="UTF-8"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
	`<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:pPr><w:outlineLvl w:val="1"/></w:pPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="MyChapter"><w:name w:val="My chapter"/><w:basedOn w:val="Heading1"/></w:style>` +
	`<w:style w:type="paragraph" w:styleId="ListBullet2"><w:name w:val="List Bullet 2"/></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/></w:style>` +
	`<w:style w:type="character" w:styleId="Strong"><w:name w:val="Strong"/><w:rPr><w:b/></w:rPr></w:style>` +
	`</w:styles>`

// Numbering is a minimal word/numbering.xml: numId 1 is bulleted, 2 numbered.
const Numbering = `<?xml version="1.0" encoding="UTF-8"?><w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
	`<w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum>` +
	`<w:abstractNum w:abstractNumId="1"><w:lvl w:ilvl="0"><w:numFmt w:val="decimal"/></w:lvl></w:abstractNum>` +
	`<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>` +
	`</w:numbering>`

// Build returns a minimal .docx containing the paragraphs.
func Build(paras ...string) []byte { return BuildWith(nil, paras...) }

// BuildWith is Build with extra parts, such as word/styles.xml.
func BuildWith(parts map[string]string, paras ...string) []byte {
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
		strings.Join(paras, "") + `</w:body></w:document>`
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"word/document.xml":   doc,
	}
	for k, v := range parts {
		files[k] = v
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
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
