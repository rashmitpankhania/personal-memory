package extraction

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"personal-memory/internal/testutil"
)

func testOCR(t *testing.T) *OCR {
	t.Helper()
	path := os.Getenv("PM_TESSERACT_PATH")
	if path == "" {
		path = "tesseract"
	}
	ocr, err := NewOCR(context.Background(), path, "eng")
	if err != nil {
		t.Skipf("tesseract not available: %v", err)
	}
	return ocr
}

func TestOCRReadsTextFromImage(t *testing.T) {
	ocr := testOCR(t)
	img := testutil.TextImage("CRED coupon code SAVE20", "Flight PNR ABC123")

	res, err := ocr.Extractor().Extract(context.Background(), bytes.NewReader(img), int64(len(img)))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SAVE20", "ABC123"} {
		if !strings.Contains(res.Content, want) {
			t.Fatalf("OCR text %q does not contain %q", res.Content, want)
		}
	}
}

func TestOCRFailsOnUnreadableImage(t *testing.T) {
	ocr := testOCR(t)
	data := []byte("\x89PNG\r\n\x1a\nbroken")
	if _, err := ocr.Extractor().Extract(context.Background(), bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("want error")
	}
}

func TestRegistryUsesOCROnlyWhenEnabled(t *testing.T) {
	withOCR := NewRegistry(&OCR{path: "tesseract", languages: "eng"})
	if ex, ok := withOCR.For("image/jpeg"); !ok || ex.Name != "tesseract_ocr" {
		t.Fatalf("jpeg extractor = %+v, %v", ex, ok)
	}
	if _, ok := withOCR.For("image/heic"); ok {
		t.Fatal("tesseract cannot read HEIC")
	}
	if _, ok := NewRegistry(nil).For("image/jpeg"); ok {
		t.Fatal("OCR is off without tesseract")
	}
}
