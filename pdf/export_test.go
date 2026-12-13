package pdf

import (
	"bytes"
	"strings"
	"testing"
)

func TestWritePDF(t *testing.T) {
	var b bytes.Buffer
	err := WritePDF(&b, "Example", "# Example\n\nA **bold** statement with [a link](https://example.com) [@Doe2020].\n\n---\n\nAfter the divider.", Reference{
		Key: "Doe2020", Authors: "Doe, Jane", Year: "2020", Title: "A study",
	})
	if err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"%PDF-1.4", "/Type /Page", "/BaseFont /Times-Roman", "Example", "bold", "link", `\(Doe, 2020\)`, "References", "Doe, J.", "After the divider.", " l S Q", "xref", "%%EOF"} {
		if !strings.Contains(out, want) {
			t.Errorf("PDF missing %q", want)
		}
	}
	if strings.Contains(out, "[@") {
		t.Error("raw citation syntax leaked into PDF")
	}
}

func TestWritePDFFormatting(t *testing.T) {
	var b bytes.Buffer
	body := "Müller’s β value is 5–10 in gene_names_here [@A].\n\n1. one\n2. two\n\n| Name | Value |\n|---|---:|\n| x | 1 |\n"
	err := WritePDF(&b, "T", body, Reference{Key: "A", Authors: "Zola, Émile", Year: "2020", Title: "A study", Venue: "Journal"})
	if err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"M\xfcller\x92s", "/BaseFont /Symbol", "5\x9610", "gene_names_here", "(1.)", "(2.)", "(Name)", "Zola, \xc9.", "/F3 11.00 Tf",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("PDF missing %q", want)
		}
	}
	if strings.Contains(out, "|") {
		t.Error("raw table syntax leaked into PDF")
	}
}
