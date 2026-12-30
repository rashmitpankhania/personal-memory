package extraction

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

const (
	MaxContentBytes = 2 << 20
	maxXMLPartBytes = 50 << 20
)

const (
	mediaDOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	mediaXLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	mediaPPTX = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
)

type Extractor struct {
	Name    string
	Version int
	extract func(ctx context.Context, r io.ReaderAt, size int64) (string, error)
}

type Result struct {
	Content   string
	Truncated bool
}

var (
	plainTextExtractor = Extractor{Name: "plain_text", Version: 1, extract: extractPlainText}
	pdfTextExtractor   = Extractor{Name: "pdf_text", Version: 1, extract: extractPDF}
	ooxmlTextExtractor = Extractor{Name: "ooxml_text", Version: 1, extract: extractOOXML}
)

var ocrMediaTypes = []string{"image/jpeg", "image/png", "image/gif", "image/webp"}

type Registry struct {
	byMediaType map[string]Extractor
}

func NewRegistry(ocr *OCR) *Registry {
	r := &Registry{byMediaType: map[string]Extractor{
		"text/plain":      plainTextExtractor,
		"application/pdf": pdfTextExtractor,
		mediaDOCX:         ooxmlTextExtractor,
		mediaXLSX:         ooxmlTextExtractor,
		mediaPPTX:         ooxmlTextExtractor,
	}}
	if ocr != nil {
		for _, t := range ocrMediaTypes {
			r.byMediaType[t] = ocr.Extractor()
		}
		if ocr.SupportsHEIF() {
			r.byMediaType["image/heic"] = ocr.HEIFExtractor()
			r.byMediaType["image/heif"] = ocr.HEIFExtractor()
		}
		if ocr.SupportsScannedPDF() {
			r.byMediaType["application/pdf"] = ocr.PDFExtractor()
		}
	}
	return r
}

func (r *Registry) For(mediaType string) (Extractor, bool) {
	ex, ok := r.byMediaType[mediaType]
	return ex, ok
}

func (r *Registry) mediaTypes() (types, names []string, versions []int32) {
	for t, ex := range r.byMediaType {
		types = append(types, t)
		names = append(names, ex.Name)
		versions = append(versions, int32(ex.Version))
	}
	return types, names, versions
}

func (e Extractor) Extract(ctx context.Context, r io.ReaderAt, size int64) (res Result, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%s panicked: %v", e.Name, v)
		}
	}()

	text, err := e.extract(ctx, r, size)
	if err != nil {
		return Result{}, err
	}
	return clean(text), nil
}

func clean(s string) Result {
	s = strings.ToValidUTF8(s, "")
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.TrimSpace(s)
	if len(s) <= MaxContentBytes {
		return Result{Content: s}
	}
	cut := MaxContentBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return Result{Content: s[:cut], Truncated: true}
}

func extractPlainText(_ context.Context, r io.ReaderAt, size int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(r, 0, size), MaxContentBytes+1))
	return string(b), err
}

func extractPDF(_ context.Context, r io.ReaderAt, size int64) (string, error) {
	doc, err := pdf.NewReader(r, size)
	if err != nil {
		return "", fmt.Errorf("open pdf: %w", err)
	}
	plain, err := doc.GetPlainText()
	if err != nil {
		return "", fmt.Errorf("read pdf text: %w", err)
	}
	b, err := io.ReadAll(io.LimitReader(plain, MaxContentBytes+1))
	return string(b), err
}

func extractOOXML(_ context.Context, r io.ReaderAt, size int64) (string, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return "", fmt.Errorf("open office file: %w", err)
	}

	var parts []*zip.File
	for _, f := range zr.File {
		if isTextPart(f.Name) {
			parts = append(parts, f)
		}
	}
	sort.Slice(parts, func(i, j int) bool {
		a, b := parts[i].Name, parts[j].Name
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})

	var out strings.Builder
	for _, f := range parts {
		if out.Len() > MaxContentBytes {
			break
		}
		if err := appendXMLText(&out, f); err != nil {
			return "", fmt.Errorf("read %s: %w", f.Name, err)
		}
		out.WriteByte('\n')
	}
	return out.String(), nil
}

func isTextPart(name string) bool {
	switch {
	case name == "word/document.xml", name == "xl/sharedStrings.xml":
		return true
	case strings.HasPrefix(name, "ppt/slides/slide") && strings.HasSuffix(name, ".xml"):
		return true
	}
	return false
}

func appendXMLText(out *strings.Builder, f *zip.File) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxXMLPartBytes))
	inText := false
	for out.Len() <= MaxContentBytes {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}

		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				out.WriteByte('\t')
			case "br":
				out.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p", "si":
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				out.Write(t)
			}
		}
	}
	return nil
}
