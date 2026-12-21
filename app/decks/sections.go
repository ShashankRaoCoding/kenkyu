package decks

import (
	"regexp"
	"strings"
)

// Section is part of a draft, as the deck editor's Draft panel offers it: a
// heading, with the sentences under it that cite papers and its figures.
type Section struct {
	Heading string `json:"heading"`
	Items   []Item `json:"items"`
}

// Item is one thing in a Section to drag onto a slide.
type Item struct {
	Kind string `json:"kind"` // sentence, figure
	Text string `json:"text"` // the sentence with its [@keys], or a figure's alt text
	Src  string `json:"src,omitempty"`
}

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdImage   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	citeMark  = regexp.MustCompile(`\[-?@`)
)

// Sections reads a draft's Markdown into sections of cited sentences and
// figures. Code blocks are skipped.
func Sections(md string) []Section {
	r := sectionReader{out: []Section{{}}} // what comes before the first heading
	inCode := false
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			r.endParagraph()
			inCode = !inCode
		} else if !inCode {
			r.line(line)
		}
	}
	r.endParagraph()
	return withContent(r.out)
}

// sectionReader builds sections line by line.
type sectionReader struct {
	out  []Section
	para []string // the lines of the paragraph being read
}

func (r *sectionReader) line(s string) {
	if m := mdHeading.FindStringSubmatch(s); m != nil {
		r.endParagraph()
		r.out = append(r.out, Section{Heading: m[2]})
		return
	}
	if figures := mdImage.FindAllStringSubmatch(s, -1); figures != nil {
		r.endParagraph()
		for _, m := range figures {
			r.add(Item{Kind: "figure", Text: m[1], Src: m[2]})
		}
		if s = strings.TrimSpace(mdImage.ReplaceAllString(s, "")); s == "" {
			return
		}
	}
	if s == "" {
		r.endParagraph()
		return
	}
	r.para = append(r.para, strings.TrimLeft(s, "-*+>0123456789. ")) // list and quote marks
}

// endParagraph keeps the sentences of the paragraph that cite something.
func (r *sectionReader) endParagraph() {
	for _, s := range sentences(strings.Join(r.para, " ")) {
		if citeMark.MatchString(s) {
			r.add(Item{Kind: "sentence", Text: s})
		}
	}
	r.para = nil
}

func (r *sectionReader) add(it Item) {
	cur := &r.out[len(r.out)-1]
	cur.Items = append(cur.Items, it)
}

// withContent drops sections with nothing to offer. A heading alone is
// something: it can be a slide's title.
func withContent(all []Section) []Section {
	keep := all[:0]
	for _, s := range all {
		if s.Heading == "" && len(s.Items) == 0 {
			continue
		}
		if s.Items == nil {
			s.Items = []Item{} // [] in JSON, not null
		}
		keep = append(keep, s)
	}
	return keep
}
