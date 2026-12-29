package capture

import (
	"bytes"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
)

var allowedMediaTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/gif":       true,
	"image/webp":      true,
	"image/heic":      true,
	"image/heif":      true,
	"application/pdf": true,
	"text/plain":      true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         true,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": true,
}

var officeTypesByExtension = map[string]string{
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}

var heicBrands = [][]byte{[]byte("heic"), []byte("heix"), []byte("hevc"), []byte("hevx"), []byte("heim"), []byte("heis")}
var heifBrands = [][]byte{[]byte("mif1"), []byte("msf1"), []byte("heif")}

func DetectMediaType(head []byte, fileName string) (string, error) {
	if t, ok := sniffHEIF(head); ok {
		return t, nil
	}

	sniffed, _, err := mime.ParseMediaType(http.DetectContentType(head))
	if err != nil {
		return "", ErrUnsupportedMediaType
	}

	if sniffed == "application/zip" {
		if t, ok := officeTypesByExtension[strings.ToLower(filepath.Ext(fileName))]; ok {
			return t, nil
		}
	}

	if !allowedMediaTypes[sniffed] {
		return "", ErrUnsupportedMediaType
	}
	return sniffed, nil
}

func sniffHEIF(head []byte) (string, bool) {
	if len(head) < 12 || !bytes.Equal(head[4:8], []byte("ftyp")) {
		return "", false
	}
	brand := head[8:12]
	for _, b := range heicBrands {
		if bytes.Equal(brand, b) {
			return "image/heic", true
		}
	}
	for _, b := range heifBrands {
		if bytes.Equal(brand, b) {
			return "image/heif", true
		}
	}
	return "", false
}
