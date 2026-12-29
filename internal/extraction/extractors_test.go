package extraction

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"personal-memory/internal/testutil"
)

func officeFile(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func extract(t *testing.T, mediaType string, data []byte) Result {
	t.Helper()
	ex, ok := NewRegistry(nil).For(mediaType)
	if !ok {
		t.Fatalf("no extractor for %s", mediaType)
	}
	res, err := ex.Extract(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	return res
}

func TestPlainText(t *testing.T) {
	res := extract(t, "text/plain", []byte("  CRED code SAVE20\x00\n"))
	if res.Content != "CRED code SAVE20" || res.Truncated {
		t.Fatalf("got %+v", res)
	}
}

func TestPDF(t *testing.T) {
	res := extract(t, "application/pdf", testutil.PDF("Flight PNR ABC123"))
	if !strings.Contains(res.Content, "PNR ABC123") {
		t.Fatalf("content = %q", res.Content)
	}
}

func TestBrokenPDFFails(t *testing.T) {
	ex, _ := NewRegistry(nil).For("application/pdf")
	data := []byte("%PDF-1.4\nnot really a pdf")
	if _, err := ex.Extract(context.Background(), bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("want error")
	}
}

func TestDOCX(t *testing.T) {
	doc := `<w:document xmlns:w="w"><w:body>
		<w:p><w:r><w:t>Invoice </w:t></w:r><w:r><w:t>INV-42</w:t></w:r></w:p>
		<w:p><w:r><w:t>Total</w:t><w:tab/><w:t>4500</w:t></w:r></w:p>
	</w:body></w:document>`
	res := extract(t, mediaDOCX, officeFile(t, map[string]string{
		"word/document.xml": doc,
		"word/styles.xml":   `<w:styles xmlns:w="w"><w:t>ignored</w:t></w:styles>`,
	}))
	if res.Content != "Invoice INV-42\nTotal\t4500" {
		t.Fatalf("content = %q", res.Content)
	}
}

func TestPPTXSlidesInOrder(t *testing.T) {
	slide := func(text string) string {
		return `<p:sld xmlns:p="p" xmlns:a="a"><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></p:sld>`
	}
	res := extract(t, mediaPPTX, officeFile(t, map[string]string{
		"ppt/slides/slide10.xml": slide("ten"),
		"ppt/slides/slide2.xml":  slide("two"),
		"ppt/slides/slide1.xml":  slide("one"),
	}))
	got := strings.Fields(res.Content)
	if strings.Join(got, " ") != "one two ten" {
		t.Fatalf("content = %q", res.Content)
	}
}

func TestUnsupportedMediaType(t *testing.T) {
	if _, ok := NewRegistry(nil).For("image/png"); ok {
		t.Fatal("images need OCR, which is off in this registry")
	}
}

func TestCleanTruncatesOnRuneBoundary(t *testing.T) {
	s := strings.Repeat("a", MaxContentBytes-1) + "é"
	res := clean(s)
	if !res.Truncated || len(res.Content) != MaxContentBytes-1 {
		t.Fatalf("truncated = %v len = %d", res.Truncated, len(res.Content))
	}
}
