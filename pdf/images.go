package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	_ "image/jpeg" // frames may be JPEG
	"image/png"
	"io"
)

// WriteImagePages writes a PDF with one picture per page, each scaled to
// fill a page of pageW × pageH points. Decks export this way: every page is
// one slide's final look, as the deck editor drew it.
func WriteImagePages(w io.Writer, title string, pictures [][]byte, pageW, pageH float64) error {
	if len(pictures) == 0 {
		return fmt.Errorf("no pages to write")
	}
	type obj struct{ body []byte }
	var objs []obj
	add := func(b []byte) int { objs = append(objs, obj{b}); return len(objs) }

	// Object numbers: 1 catalog, 2 pages, 3 info; then per page: page,
	// contents, image.
	add(nil) // catalog, filled in below
	add(nil) // pages
	add([]byte(fmt.Sprintf("<< /Title %s /Producer (kenrei) >>", pdfString(title))))
	var kids []int
	for i, pic := range pictures {
		img, _, err := image.Decode(bytes.NewReader(pic))
		if err != nil {
			return fmt.Errorf("page %d: %w", i+1, err)
		}
		b := img.Bounds()
		raw := make([]byte, 0, b.Dx()*b.Dy()*3)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				raw = append(raw, byte(r>>8), byte(g>>8), byte(bl>>8))
			}
		}
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		zw.Write(raw)
		zw.Close()
		imgBody := fmt.Appendf(nil, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n", b.Dx(), b.Dy(), z.Len())
		imgBody = append(append(imgBody, z.Bytes()...), "\nendstream"...)
		content := fmt.Sprintf("q %.2f 0 0 %.2f 0 0 cm /Im0 Do Q", pageW, pageH)
		pageNum := len(objs) + 1
		add([]byte(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			pageW, pageH, pageNum+2, pageNum+1)))
		add([]byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)))
		add(imgBody)
		kids = append(kids, pageNum)
	}
	objs[0].body = []byte("<< /Type /Catalog /Pages 2 0 R >>")
	var kb bytes.Buffer
	for _, k := range kids {
		fmt.Fprintf(&kb, "%d 0 R ", k)
	}
	objs[1].body = []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kb.String(), len(kids)))

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		out.Write(o.body)
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 3 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	_, err := w.Write(out.Bytes())
	return err
}

// pdfString writes s as a PDF literal string, keeping to Latin-1.
func pdfString(s string) string {
	var b bytes.Buffer
	b.WriteByte('(')
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 32:
		case r < 256:
			b.WriteByte(byte(r))
		default:
			b.WriteByte('?')
		}
	}
	b.WriteByte(')')
	return b.String()
}

// pngSize is used by tests: the size of a PNG without decoding its pixels.
func pngSize(b []byte) (int, int, error) {
	c, err := png.DecodeConfig(bytes.NewReader(b))
	return c.Width, c.Height, err
}
