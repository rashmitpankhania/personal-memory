package extraction

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const (
	ocrTimeout        = 2 * time.Minute
	maxOCRErrorLength = 500
)

type OCR struct {
	path      string
	languages string
	Version   string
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

	return &OCR{path: resolved, languages: languages, Version: strings.TrimSpace(version)}, nil
}

func (o *OCR) Extractor() Extractor {
	return Extractor{Name: "tesseract_ocr", Version: 1, extract: o.extract}
}

func (o *OCR) extract(ctx context.Context, r io.ReaderAt, size int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, o.path, "stdin", "stdout", "-l", o.languages, "--psm", "3")
	cmd.Stdin = io.NewSectionReader(r, 0, size)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > maxOCRErrorLength {
			msg = msg[:maxOCRErrorLength]
		}
		return "", fmt.Errorf("tesseract: %w: %s", err, msg)
	}
	return stdout.String(), nil
}
