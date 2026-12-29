package capture

import (
	"errors"
	"testing"
)

func TestDetectMediaType(t *testing.T) {
	tests := []struct {
		name     string
		head     []byte
		fileName string
		want     string
		wantErr  error
	}{
		{"png", []byte("\x89PNG\r\n\x1a\n0000"), "a.png", "image/png", nil},
		{"jpeg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF"), "a.jpg", "image/jpeg", nil},
		{"pdf", []byte("%PDF-1.7\n"), "ticket.pdf", "application/pdf", nil},
		{"plain text", []byte("discount code CRED50"), "note.txt", "text/plain", nil},
		{"heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"), "IMG_0001.HEIC", "image/heic", nil},
		{"docx", []byte("PK\x03\x04\x14\x00\x06\x00"), "Invoice.DOCX", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", nil},
		{"plain zip", []byte("PK\x03\x04\x14\x00\x06\x00"), "archive.zip", "", ErrUnsupportedMediaType},
		{"html", []byte("<!DOCTYPE html><html>"), "page.html", "", ErrUnsupportedMediaType},
		{"executable", []byte("MZ\x90\x00\x03\x00\x00\x00"), "photo.jpg", "", ErrUnsupportedMediaType},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DetectMediaType(tt.head, tt.fileName)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
