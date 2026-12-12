package docx

import (
	"bytes"
	"reflect"
	"testing"

	td "github.com/ShashankRaoCoding/kenkyu/internal/testdocx"
)

// library resolves the works these tests cite: Pratapa 2020 by DOI, Smith
// and Doe by name and year. Anything else is not in the library.
func library(it Item) (string, bool) {
	switch {
	case it.DOI == "10.1038/s41592-019-0690-6":
		return "Pratapa2020", true
	case it.Family == "Smith" && it.Year == "2020":
		return "Smith2020", true
	case it.Family == "Doe" && it.Year == "2019":
		return "Doe2019", true
	}
	return "", false
}

func toMarkdown(t *testing.T, paras ...string) (string, MarkdownReport) {
	t.Helper()
	b := td.BuildWith(map[string]string{"word/styles.xml": td.Styles, "word/numbering.xml": td.Numbering}, paras...)
	md, rep, err := ToMarkdown(bytes.NewReader(b), int64(len(b)), library)
	if err != nil {
		t.Fatal(err)
	}
	return md, rep
}

func TestMarkdownStructure(t *testing.T) {
	md, rep := toMarkdown(t,
		td.Styled("Title", td.Text("Network benchmarking")),
		td.Styled("Heading1", td.Text("Introduction")),
		td.Para(td.Text("Plain text with "), td.Bold("bold"), td.Text(", "), td.Italic("italic "), td.Text("and "),
			`<w:r><w:rPr><w:rStyle w:val="Strong"/></w:rPr><w:t>strong</w:t></w:r>`, td.Text(" words.")),
		td.Para(),
		td.Styled("Heading2", td.Text("Aims")),
		td.ListItem("1", 0, td.Text("first bullet")),
		td.ListItem("1", 1, td.Text("nested bullet")),
		td.ListItem("2", 0, td.Text("numbered")),
		td.Styled("ListBullet2", td.Text("styled nested bullet")),
		td.Styled("Quote", td.Text("A quoted passage.")),
		td.Styled("MyChapter", td.Text("Custom chapter style")),
		`<w:p><w:pPr><w:outlineLvl w:val="2"/></w:pPr>`+td.Text("Outline-level heading")+`</w:p>`,
	)
	want := "# Network benchmarking\n\n" +
		"# Introduction\n\n" +
		"Plain text with **bold**, *italic* and **strong** words.\n\n" +
		"## Aims\n\n" +
		"- first bullet\n  - nested bullet\n1. numbered\n  - styled nested bullet\n\n" +
		"> A quoted passage.\n\n" +
		"# Custom chapter style\n\n" +
		"### Outline-level heading\n"
	if md != want {
		t.Errorf("markdown:\n%s\nwant:\n%s", md, want)
	}
	if rep.Title != "Network benchmarking" {
		t.Errorf("title = %q", rep.Title)
	}
}

func TestMarkdownCitations(t *testing.T) {
	md, rep := toMarkdown(t,
		td.Para(
			td.Text("Inference is hard "),
			td.Field("(Pratapa et al., 2020)", td.Item{DOI: "10.1038/s41592-019-0690-6", Family: "Pratapa", Year: "2020"}),
			td.Text(". Both agree "),
			td.ContentControl("(Smith, 2020; Doe, 2019)", td.Item{Family: "Smith", Year: "2020"}, td.Item{Family: "Doe", Year: "2019"}),
			td.Text(". One is missing "),
			td.Field("(Smith, 2020; Roe, 2018)", td.Item{Family: "Smith", Year: "2020"}, td.Item{Family: "Roe", Year: "2018"}),
			td.Text("."),
		),
		td.Para(td.Text("Typed ones convert (Smith et al., 2020; Doe, 2019), narrative Smith (2020) and prefixed (see Doe, 2019) do not, nor does prose (between 1990 and 2000) or an unknown work (Roe, 2018).")),
		td.Styled("Heading1", td.Text("References")),
		td.Bibliography("Doe, J. (2019). A paper. Journal.", "Smith, A. (2020). Another. Journal."),
	)
	want := "Inference is hard [@Pratapa2020]. Both agree [@Smith2020; @Doe2019]. One is missing (Smith, 2020; Roe, 2018).\n\n" +
		"Typed ones convert [@Smith2020; @Doe2019], narrative Smith (2020) and prefixed (see Doe, 2019) do not, nor does prose (between 1990 and 2000) or an unknown work (Roe, 2018).\n"
	if md != want {
		t.Errorf("markdown:\n%s\nwant:\n%s", md, want)
	}
	if rep.Citations != 5 || rep.Linked != 3 {
		t.Errorf("citations %d, linked %d; want 5, 3", rep.Citations, rep.Linked)
	}
	if !reflect.DeepEqual(rep.Kept, []string{"(Smith, 2020; Roe, 2018)", "(Roe, 2018)"}) {
		t.Errorf("kept = %q", rep.Kept)
	}
}

func TestMarkdownEscaping(t *testing.T) {
	md, _ := toMarkdown(t,
		td.Para(td.Text("# not a heading, 5 * 3, snake_case stays, _under_ and a typed [@key].")),
		td.Para(td.Text("1. not a list")),
	)
	want := "\\# not a heading, 5 \\* 3, snake_case stays, \\_under\\_ and a typed \\[@key].\n\n1\\. not a list\n"
	if md != want {
		t.Errorf("markdown:\n%q\nwant:\n%q", md, want)
	}
}

// The reference list is no longer read as cited sentences when seeding.
func TestBibliographySkippedWhenSeeding(t *testing.T) {
	got := extract(t, td.Bibliography("Smith, A. (2020). Gene networks (Smith, 2020). Journal."))
	if len(got) != 0 {
		t.Errorf("want no sentences from the reference list, got %+v", got)
	}
}
