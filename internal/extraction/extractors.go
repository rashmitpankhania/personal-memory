package extraction

import (
	"archive/zip"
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
	extract func(r io.ReaderAt, size int64) (string, error)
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

func ForMediaType(mediaType string) (Extractor, bool) {
	switch mediaType {
	case "text/plain":
		return plainTextExtractor, true
	case "application/pdf":
		return pdfTextExtractor, true
	case mediaDOCX, mediaXLSX, mediaPPTX:
		return ooxmlTextExtractor, true
	}
	return Extractor{}, false
}

func (e Extractor) Extract(r io.ReaderAt, size int64) (res Result, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%s panicked: %v", e.Name, v)
		}
	}()

	text, err := e.extract(r, size)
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

func extractPlainText(r io.ReaderAt, size int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(r, 0, size), MaxContentBytes+1))
	return string(b), err
}

func extractPDF(r io.ReaderAt, size int64) (string, error) {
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

func extractOOXML(r io.ReaderAt, size int64) (string, error) {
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
