package extraction

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ocrTimeout        = 2 * time.Minute
	maxOCRErrorLength = 500
	maxOCRPages       = 20
	pdfRenderDPI      = 200
)

type OCR struct {
	path        string
	languages   string
	heifConvert string
	pdftoppm    string
	Version     string
}

func NewOCR(ctx context.Context, path, languages string) (*OCR, error) {
	resolved, err := exec.LookPath(path)
	if err != nil {
		return nil, fmt.Errorf("tesseract not found: %w", err)
	}

	out, err := exec.CommandContext(ctx, resolved, "--version").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("run tesseract --version: %w", err)
	}
	version, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")

	o := &OCR{path: resolved, languages: languages, Version: strings.TrimSpace(version)}
	o.heifConvert, _ = exec.LookPath("heif-convert")
	o.pdftoppm, _ = exec.LookPath("pdftoppm")
	return o, nil
}

func (o *OCR) SupportsHEIF() bool {
	return o.heifConvert != ""
}

func (o *OCR) SupportsScannedPDF() bool {
	return o.pdftoppm != ""
}

func (o *OCR) Extractor() Extractor {
	return Extractor{Name: "tesseract_ocr", Version: 1, extract: o.extractImage}
}

func (o *OCR) HEIFExtractor() Extractor {
	return Extractor{Name: "heif_tesseract_ocr", Version: 1, extract: o.extractHEIF}
}

func (o *OCR) PDFExtractor() Extractor {
	return Extractor{Name: "pdf_text_or_ocr", Version: 1, extract: o.extractPDF}
}

func (o *OCR) extractImage(ctx context.Context, r io.ReaderAt, size int64) (string, error) {
	return o.tesseract(ctx, "stdin", io.NewSectionReader(r, 0, size))
}

func (o *OCR) extractHEIF(ctx context.Context, r io.ReaderAt, size int64) (string, error) {
	dir, err := os.MkdirTemp("", "pm-heif-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	input := filepath.Join(dir, "input.heic")
	if err := writeFile(input, r, size); err != nil {
		return "", err
	}
	output := filepath.Join(dir, "converted.png")
	if err := o.run(ctx, o.heifConvert, input, output); err != nil {
		return "", fmt.Errorf("heif-convert: %w", err)
	}
	return o.tesseract(ctx, output, nil)
}

func (o *OCR) extractPDF(ctx context.Context, r io.ReaderAt, size int64) (string, error) {
	text, textErr := extractPDF(ctx, r, size)
	if textErr == nil && strings.TrimSpace(clean(text).Content) != "" {
		return text, nil
	}

	pages, err := o.ocrPDFPages(ctx, r, size)
	if err != nil {
		if textErr != nil {
			return "", textErr
		}
		return "", err
	}
	return pages, nil
}

func (o *OCR) ocrPDFPages(ctx context.Context, r io.ReaderAt, size int64) (string, error) {
	dir, err := os.MkdirTemp("", "pm-pdf-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	input := filepath.Join(dir, "input.pdf")
	if err := writeFile(input, r, size); err != nil {
		return "", err
	}
	if err := o.run(ctx, o.pdftoppm, "-r", strconv.Itoa(pdfRenderDPI), "-png", "-l", strconv.Itoa(maxOCRPages), input, filepath.Join(dir, "page")); err != nil {
		return "", fmt.Errorf("pdftoppm: %w", err)
	}

	pages, err := filepath.Glob(filepath.Join(dir, "page-*.png"))
	if err != nil {
		return "", err
	}
	sort.Strings(pages)

	var out strings.Builder
	for _, page := range pages {
		text, err := o.tesseract(ctx, page, nil)
		if err != nil {
			return "", err
		}
		out.WriteString(text)
		out.WriteString("\n\n")
		if out.Len() > MaxContentBytes {
			break
		}
	}
	return out.String(), nil
}

func (o *OCR) tesseract(ctx context.Context, input string, stdin io.Reader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, o.path, input, "stdout", "-l", o.languages, "--psm", "3")
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("tesseract: %w: %s", err, trimError(stderr.String()))
	}
	return stdout.String(), nil
}

func (o *OCR) run(ctx context.Context, program string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, trimError(stderr.String()))
	}
	return nil
}

func writeFile(path string, r io.ReaderAt, size int64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.NewSectionReader(r, 0, size)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func trimError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > maxOCRErrorLength {
		msg = msg[:maxOCRErrorLength]
	}
	return msg
}
