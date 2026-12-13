package docx

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestApaCitationsAndReferences(t *testing.T) {
	refs := []Reference{
		{Key: "Doe2020", Authors: "Doe, Jane; Roe, Richard", Year: "2020", Title: "A study", Venue: "Journal of Testing", DOI: "10.1234/example"},
		{Key: "Smith2019", Authors: "Smith, John", Year: "2019", Title: "Earlier work", Venue: "Methods Quarterly"},
	}
	var b bytes.Buffer
	if err := WriteDocx(&b, "Example", "Prior work [@Smith2019] says it. [@Doe2020; @Smith2019]", refs...); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var document string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			p, _ := io.ReadAll(rc)
			rc.Close()
			document = string(p)
		}
	}
	for _, want := range []string{"(Smith, 2019)", "(Doe &amp; Roe, 2020; Smith, 2019)", "References", "Smith, J.", "Doe, J.", "https://doi.org/10.1234/example"} {
		if !strings.Contains(document, want) {
			t.Errorf("document missing APA text %q", want)
		}
	}
	if strings.Contains(document, "[@") {
		t.Error("Pandoc citation key leaked into DOCX")
	}
}

func TestApaCitationVariants(t *testing.T) {
	refs := []Reference{
		{Key: "Doe2020", Authors: "Doe, Jane", Year: "2020", Title: "A study"},
		{Key: "Smith2019", Authors: "Smith, John", Year: "2019", Title: "Earlier work"},
	}
	var b bytes.Buffer
	if err := WriteDocx(&b, "Example", "Doe @Doe2020 found it; [-@Smith2019] and [@Doe2020; @Smith2019]", refs...); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var document string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			p, _ := io.ReadAll(rc)
			rc.Close()
			document = string(p)
		}
	}
	for _, want := range []string{"Doe (2020)", "(2019)", "(Doe, 2020; Smith, 2019)", "References"} {
		if !strings.Contains(document, want) {
			t.Errorf("document missing APA text %q", want)
		}
	}
	if strings.Contains(document, "[@") {
		t.Error("Pandoc citation key leaked into DOCX")
	}
}

func TestWriteDocx(t *testing.T) {
	var b bytes.Buffer
	err := WriteDocx(&b, "Example", "# Introduction\n\nA **bold** statement with [a link](https://example.com).\n\n---\n\nAfter the divider.")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatalf("not a DOCX zip: %v", err)
	}
	var document, styles string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			p, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			document = string(p)
		}
		if f.Name == "word/styles.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			p, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			styles = string(p)
		}
	}
	if document == "" {
		t.Fatal("word/document.xml is missing")
	}
	for _, want := range []string{"Introduction", "A bold statement with a link.", "After the divider.", "<w:pBdr>"} {
		if !strings.Contains(document, want) {
			t.Errorf("document missing %q", want)
		}
	}
	if !strings.Contains(styles, `w:ascii="Georgia"`) {
		t.Error("Georgia font was not set as the document default")
	}
	if strings.Contains(document, "**") {
		t.Error("Markdown emphasis markers leaked into DOCX")
	}
}
