package docx

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
)

// segment is a stretch of a paragraph: text in one format, or a citation.
type segment struct {
	text string
	cite *Citation // non-nil: this segment is a citation
	fmt  runFormat
}

// runFormat is the direct formatting of a run, plus its character style.
type runFormat struct {
	bold, italic, boldSet, italicSet bool
	style                            string // character style id (w:rStyle)
}

// para is one paragraph: its text and citations, and what Markdown needs
// to know about its kind.
type para struct {
	segs    []segment
	style   string // paragraph style id (w:pStyle)
	outline int    // w:outlineLvl set on the paragraph, else -1
	list    bool   // has w:numPr
	numID   string
	ilvl    int
}

// paragraphs reads the paragraphs of word/document.xml.
func paragraphs(r io.Reader) ([]para, error) {
	dec := xml.NewDecoder(r)
	w := walker{cur: newPara()}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return w.paras, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			w.start(t)
		case xml.EndElement:
			w.end(t)
		case xml.CharData:
			w.chars(string(t))
		}
	}
}

func newPara() para { return para{outline: -1} }

// walker follows the XML from tag to tag.
type walker struct {
	paras []para    // finished
	cur   para      // being read
	run   runFormat // of the text being read
	in    depths
	open  markup
}

// depths counts the elements the walker is inside of.
type depths struct {
	para, paraProps, run, deleted int
	text, instr                   bool
}

// start handles an opening tag.
func (w *walker) start(t xml.StartElement) {
	switch t.Name.Local {
	case "p":
		if w.in.para == 0 {
			w.cur = newPara()
		}
		w.in.para++
	case "pPr":
		w.in.paraProps++
	case "pStyle", "outlineLvl", "numId", "ilvl":
		if w.in.paraProps > 0 && w.in.para == 1 {
			w.cur.setProperty(t.Name.Local, attr(t, "val"))
		}
	case "r":
		w.in.run++
		w.run = runFormat{}
	case "b", "i", "rStyle":
		if w.in.run > 0 && w.in.paraProps == 0 {
			w.run.setProperty(t.Name.Local, attr(t, "val"))
		}
	case "t":
		w.in.text = true
	case "instrText":
		w.in.instr = true
	case "del":
		w.in.deleted++
	case "tab", "br", "cr":
		w.write(" ")
	case "fldChar":
		w.fieldChar(attr(t, "fldCharType"))
	case "fldSimple":
		w.open.beginField(attr(t, "instr"), true)
	case "sdt":
		w.open.controls = append(w.open.controls, &control{})
	case "tag":
		if c := w.open.control(); c != nil {
			c.tag = attr(t, "val")
		}
	case "sdtContent":
		if c := w.open.control(); c != nil {
			c.content = true
		}
	}
}

// end handles a closing tag.
func (w *walker) end(t xml.EndElement) {
	switch t.Name.Local {
	case "p":
		w.in.para--
		if w.in.para == 0 {
			w.paras = append(w.paras, w.cur)
			w.cur.segs = nil
		}
	case "pPr":
		w.in.paraProps--
	case "r":
		w.in.run--
		w.run = runFormat{}
	case "t":
		w.in.text = false
	case "instrText":
		w.in.instr = false
	case "del":
		w.in.deleted--
	case "fldSimple":
		w.endField()
	case "sdt":
		w.endControl()
	}
}

// chars handles the text between tags.
func (w *walker) chars(s string) {
	if f := w.open.field(); w.in.instr && f != nil {
		f.instr.WriteString(s)
	} else if w.in.text {
		w.write(s)
	}
}

// write puts text where it belongs: in the open citation, in the paragraph,
// or nowhere if it is deleted or generated.
func (w *walker) write(s string) {
	if w.in.deleted > 0 || w.open.generated() {
		return
	}
	if f := w.open.field(); f != nil {
		if c := w.open.citationField(); c != nil {
			if f.inResult {
				c.result.WriteString(s)
			}
			return
		}
		if !f.inResult {
			return
		}
	}
	if c := w.open.citationControl(); c != nil {
		c.text.WriteString(s)
		return
	}
	segs := w.cur.segs
	if n := len(segs); n > 0 && segs[n-1].cite == nil && segs[n-1].fmt == w.run {
		segs[n-1].text += s
		return
	}
	w.cur.segs = append(segs, segment{text: s, fmt: w.run})
}

// cite adds a citation to the paragraph.
func (w *walker) cite(c Citation) { w.cur.segs = append(w.cur.segs, segment{cite: &c}) }

// fieldChar handles the marks around a field: begin, its instruction,
// separate, its result, end.
func (w *walker) fieldChar(kind string) {
	switch kind {
	case "begin":
		w.open.beginField("", false)
	case "separate":
		if f := w.open.field(); f != nil {
			f.inResult = true
		}
	case "end":
		w.endField()
	}
}

// endField emits a citation for a citation field. Other fields (page
// numbers, cross references) already had their result text written.
func (w *walker) endField() {
	f := w.open.endField()
	if f == nil || !isCiteInstr(f.instr.String()) {
		return
	}
	c := Citation{Text: strings.TrimSpace(f.result.String()), Source: "field"}
	if _, js, ok := strings.Cut(f.instr.String(), "{"); ok {
		c.Items = cslItems("{" + js)
	}
	w.cite(c)
}

// endControl emits a citation for a Mendeley Cite content control.
func (w *walker) endControl() {
	c := w.open.endControl()
	if c == nil || !isCiteTag(c.tag) {
		return
	}
	w.cite(Citation{Text: strings.TrimSpace(c.text.String()), Source: "content-control", Items: mendeleyTag(c.tag)})
}

// setProperty reads one paragraph property (inside w:pPr).
func (p *para) setProperty(name, val string) {
	switch name {
	case "pStyle":
		p.style = val
	case "outlineLvl":
		if n, err := strconv.Atoi(val); err == nil {
			p.outline = n
		}
	case "numId":
		p.numID = val
		p.list = val != "0"
	case "ilvl":
		p.ilvl, _ = strconv.Atoi(val)
	}
}

// setProperty reads one run property (inside w:rPr).
func (f *runFormat) setProperty(name, val string) {
	switch name {
	case "b":
		f.bold, f.boldSet = isOn(val), true
	case "i":
		f.italic, f.italicSet = isOn(val), true
	case "rStyle":
		f.style = val
	}
}

// isOn reads a switch: <w:b/> and <w:b w:val="true"/> turn formatting on,
// w:val="0" or "false" off.
func isOn(val string) bool { return val != "0" && val != "false" && val != "off" && val != "none" }

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
