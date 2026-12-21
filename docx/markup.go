package docx

import (
	"strings"
)

// markup is the fields and content controls the walker is inside of,
// innermost last. Citations live in both.
type markup struct {
	fields   []*field
	controls []*control
}

// field is a Word field: an instruction, and the text it last produced.
type field struct {
	instr    strings.Builder
	inResult bool
	result   strings.Builder
}

// control is a content control (w:sdt).
type control struct {
	tag     string
	content bool // inside its w:sdtContent
	text    strings.Builder
}

func (m *markup) beginField(instr string, inResult bool) {
	f := &field{inResult: inResult}
	f.instr.WriteString(instr)
	m.fields = append(m.fields, f)
}

// field is the innermost open field, or nil.
func (m *markup) field() *field { return last(m.fields) }

// control is the innermost open content control, or nil.
func (m *markup) control() *control { return last(m.controls) }

// endField closes the innermost field and returns it, or nil.
func (m *markup) endField() *field {
	f := last(m.fields)
	if f != nil {
		m.fields = m.fields[:len(m.fields)-1]
	}
	return f
}

// endControl closes the innermost content control and returns it, or nil.
func (m *markup) endControl() *control {
	c := last(m.controls)
	if c != nil {
		m.controls = m.controls[:len(m.controls)-1]
	}
	return c
}

func last[T any](open []*T) *T {
	if len(open) == 0 {
		return nil
	}
	return open[len(open)-1]
}

// citationField is the innermost citation field, or nil. Text inside one
// belongs to the citation, however deeply it is nested.
func (m *markup) citationField() *field {
	for i := len(m.fields) - 1; i >= 0; i-- {
		if isCiteInstr(m.fields[i].instr.String()) {
			return m.fields[i]
		}
	}
	return nil
}

// citationControl is the innermost citation content control, or nil.
func (m *markup) citationControl() *control {
	for i := len(m.controls) - 1; i >= 0; i-- {
		if c := m.controls[i]; c.content && isCiteTag(c.tag) {
			return c
		}
	}
	return nil
}

// generated reports being inside a bibliography or table of contents, which
// is generated text, not prose.
func (m *markup) generated() bool {
	for _, f := range m.fields {
		if isDropInstr(f.instr.String()) {
			return true
		}
	}
	for _, c := range m.controls {
		if c.content && isDropTag(c.tag) {
			return true
		}
	}
	return false
}

// isDropInstr reports fields whose text is generated from elsewhere: a
// reference list (Mendeley, Zotero, EndNote) or a table of contents.
func isDropInstr(instr string) bool {
	s := strings.TrimSpace(instr)
	return strings.Contains(s, "BIBLIOGRAPHY") || strings.HasPrefix(s, "ADDIN ZOTERO_BIBL") ||
		strings.HasPrefix(s, "ADDIN EN.REFLIST") || strings.HasPrefix(s, "TOC ") || s == "TOC"
}

// isDropTag reports a content control that holds a reference list.
func isDropTag(tag string) bool { return strings.HasPrefix(tag, "MENDELEY_BIBLIOGRAPHY") }

// isCiteTag reports a content control that holds a citation.
func isCiteTag(tag string) bool { return strings.HasPrefix(tag, "MENDELEY_CITATION") }

// isCiteInstr reports fields that are citations.
func isCiteInstr(instr string) bool {
	s := strings.TrimSpace(instr)
	return strings.HasPrefix(s, "ADDIN CSL_CITATION") ||
		strings.HasPrefix(s, "ADDIN ZOTERO_ITEM") ||
		strings.HasPrefix(s, "ADDIN Mendeley Citation")
}
