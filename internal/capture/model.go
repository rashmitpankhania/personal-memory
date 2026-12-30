package capture

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

type Source string

const (
	SourceIOSShare Source = "ios_share"
	SourceIOSApp   Source = "ios_app"
	SourceWeb      Source = "web"
	SourceAPI      Source = "api"
)

func ParseSource(s string) (Source, bool) {
	switch src := Source(s); src {
	case SourceIOSShare, SourceIOSApp, SourceWeb, SourceAPI:
		return src, true
	}
	return "", false
}

type Capture struct {
	ID         uuid.UUID `json:"id"`
	Source     Source    `json:"source"`
	Text       *string   `json:"text"`
	URL        *string   `json:"url"`
	CapturedAt time.Time `json:"captured_at"`
	ReceivedAt time.Time `json:"received_at"`
	Files      []File    `json:"files"`
}

type File struct {
	ID               uuid.UUID `json:"id"`
	CaptureID        uuid.UUID `json:"-"`
	Position         int       `json:"position"`
	SHA256           string    `json:"sha256"`
	FileName         string    `json:"file_name"`
	MediaType        string    `json:"media_type"`
	SizeBytes        int64     `json:"size_bytes"`
	ExtractionStatus string    `json:"extraction_status"`
	Extractor        *string   `json:"extractor"`
}

type SearchHit struct {
	Capture     Capture `json:"capture"`
	Rank        float32 `json:"rank"`
	MatchedFile *string `json:"matched_file"`
	Snippet     string  `json:"snippet"`
}

var (
	ErrNotFound             = errors.New("not found")
	ErrUnsupportedMediaType = errors.New("unsupported media type")
)

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}
