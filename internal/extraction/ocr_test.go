package extraction

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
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
	tesseractOnly := NewRegistry(&OCR{path: "tesseract", languages: "eng"})
	if ex, ok := tesseractOnly.For("image/jpeg"); !ok || ex.Name != "tesseract_ocr" {
		t.Fatalf("jpeg extractor = %+v, %v", ex, ok)
	}
	if _, ok := tesseractOnly.For("image/heic"); ok {
		t.Fatal("HEIC needs heif-convert")
	}
	if ex, _ := tesseractOnly.For("application/pdf"); ex.Name != "pdf_text" {
		t.Fatalf("pdf extractor without pdftoppm = %q", ex.Name)
	}

	allTools := NewRegistry(&OCR{path: "tesseract", languages: "eng", heifConvert: "heif-convert", pdftoppm: "pdftoppm"})
	if ex, ok := allTools.For("image/heic"); !ok || ex.Name != "heif_tesseract_ocr" {
		t.Fatalf("heic extractor = %+v, %v", ex, ok)
	}
	if ex, _ := allTools.For("application/pdf"); ex.Name != "pdf_text_or_ocr" {
		t.Fatalf("pdf extractor with pdftoppm = %q", ex.Name)
	}

	if _, ok := NewRegistry(nil).For("image/jpeg"); ok {
		t.Fatal("OCR is off without tesseract")
	}
}

func TestOCRReadsHEIC(t *testing.T) {
	ocr := testOCR(t)
	if !ocr.SupportsHEIF() {
		t.Skip("heif-convert not available")
	}
	encoder, err := exec.LookPath("heif-enc")
	if err != nil {
		t.Skip("heif-enc not available")
	}

	dir := t.TempDir()
	png := filepath.Join(dir, "photo.png")
	heic := filepath.Join(dir, "photo.heic")
	if err := os.WriteFile(png, testutil.TextImage("Parking level B2 spot 47"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(encoder, "-q", "90", png, "-o", heic).CombinedOutput(); err != nil {
		t.Skipf("heif-enc cannot encode here: %v %s", err, out)
	}
	data, err := os.ReadFile(heic)
	if err != nil {
		t.Fatal(err)
	}

	res, err := ocr.HEIFExtractor().Extract(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content, "B2") || !strings.Contains(res.Content, "47") {
		t.Fatalf("OCR text %q", res.Content)
	}
}

func TestOCRReadsScannedPDF(t *testing.T) {
	ocr := testOCR(t)
	if !ocr.SupportsScannedPDF() {
		t.Skip("pdftoppm not available")
	}

	data := testutil.ScannedPDF("Electricity bill INV-7781", "Amount due 2450")
	if res := extract(t, "application/pdf", data); res.Content != "" {
		t.Fatalf("scanned PDF should have no text layer, got %q", res.Content)
	}

	res, err := ocr.PDFExtractor().Extract(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content, "INV-7781") || !strings.Contains(res.Content, "2450") {
		t.Fatalf("OCR text %q", res.Content)
	}
}

func TestPDFTextLayerIsUsedBeforeOCR(t *testing.T) {
	ocr := &OCR{path: "tesseract-that-does-not-exist", languages: "eng", pdftoppm: "pdftoppm-that-does-not-exist"}
	data := testutil.PDF("Flight PNR ABC123")

	res, err := ocr.PDFExtractor().Extract(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content, "PNR ABC123") {
		t.Fatalf("content = %q", res.Content)
	}
}
