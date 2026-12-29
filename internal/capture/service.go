package capture

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"personal-memory/internal/blob"
)

const (
	MaxTextBytes       = 1 << 20
	MaxURLBytes        = 8 << 10
	MaxFilesPerCapture = 20
	maxFileNameRunes   = 255
	sniffBytes         = 512
)

type Service struct {
	repo          *Repository
	blobs         *blob.Store
	maxFileBytes  int64
	now           func() time.Time
	onFilesStored func()
}

func NewService(repo *Repository, blobs *blob.Store, maxFileBytes int64, onFilesStored func()) *Service {
	if onFilesStored == nil {
		onFilesStored = func() {}
	}
	return &Service{repo: repo, blobs: blobs, maxFileBytes: maxFileBytes, now: time.Now, onFilesStored: onFilesStored}
}

type StagedFile struct {
	SHA256    string
	SizeBytes int64
	FileName  string
	MediaType string
}

type NewCapture struct {
	Source         Source
	Text           string
	URL            string
	CapturedAt     *time.Time
	Files          []StagedFile
	IdempotencyKey string
}

func (s *Service) StageFile(r io.Reader, fileName string) (StagedFile, error) {
	br := bufio.NewReaderSize(r, sniffBytes)
	head, err := br.Peek(sniffBytes)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return StagedFile{}, fmt.Errorf("read file: %w", err)
	}
	if len(head) == 0 {
		return StagedFile{}, &ValidationError{Message: "file is empty"}
	}

	name := cleanFileName(fileName)
	mediaType, err := DetectMediaType(head, name)
	if err != nil {
		return StagedFile{}, err
	}

	written, err := s.blobs.Write(br, s.maxFileBytes)
	if err != nil {
		return StagedFile{}, err
	}

	return StagedFile{
		SHA256:    written.SHA256,
		SizeBytes: written.Size,
		FileName:  name,
		MediaType: mediaType,
	}, nil
}

func (s *Service) Create(ctx context.Context, in NewCapture) (Capture, bool, error) {
	in.URL = strings.TrimSpace(in.URL)
	if err := validate(in); err != nil {
		return Capture{}, false, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return Capture{}, false, fmt.Errorf("generate id: %w", err)
	}

	c := Capture{
		ID:         id,
		Source:     in.Source,
		Text:       nonEmpty(in.Text),
		URL:        nonEmpty(in.URL),
		CapturedAt: s.now().UTC(),
		Files:      make([]File, 0, len(in.Files)),
	}
	if in.CapturedAt != nil {
		c.CapturedAt = in.CapturedAt.UTC()
	}

	for i, f := range in.Files {
		fileID, err := uuid.NewV7()
		if err != nil {
			return Capture{}, false, fmt.Errorf("generate file id: %w", err)
		}
		c.Files = append(c.Files, File{
			ID:               fileID,
			CaptureID:        c.ID,
			Position:         i,
			SHA256:           f.SHA256,
			FileName:         f.FileName,
			MediaType:        f.MediaType,
			SizeBytes:        f.SizeBytes,
			ExtractionStatus: "pending",
		})
	}

	saved, created, err := s.repo.Create(ctx, c, nonEmpty(in.IdempotencyKey))
	if err == nil && created && len(saved.Files) > 0 {
		s.onFilesStored()
	}
	return saved, created, err
}

const MaxSearchQueryBytes = 500

func (s *Service) Search(ctx context.Context, query string, limit int) ([]SearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, &ValidationError{Message: "q is required"}
	}
	if len(query) > MaxSearchQueryBytes {
		return nil, &ValidationError{Message: "q is too long"}
	}
	return s.repo.Search(ctx, query, limit)
}

func (s *Service) FindByIdempotencyKey(ctx context.Context, key string) (Capture, error) {
	return s.repo.FindByIdempotencyKey(ctx, key)
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (Capture, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) List(ctx context.Context, before *uuid.UUID, limit int) ([]Capture, error) {
	return s.repo.List(ctx, before, limit)
}

func (s *Service) GetFile(ctx context.Context, id uuid.UUID) (File, error) {
	return s.repo.GetFile(ctx, id)
}

func validate(in NewCapture) error {
	if strings.TrimSpace(in.Text) == "" && strings.TrimSpace(in.URL) == "" && len(in.Files) == 0 {
		return &ValidationError{Message: "capture needs text, url, or at least one file"}
	}
	if len(in.Text) > MaxTextBytes {
		return &ValidationError{Message: "text is too long"}
	}
	if !utf8.ValidString(in.Text) {
		return &ValidationError{Message: "text must be valid UTF-8"}
	}
	if in.URL != "" {
		if err := validateURL(in.URL); err != nil {
			return err
		}
	}
	if len(in.Files) > MaxFilesPerCapture {
		return &ValidationError{Message: fmt.Sprintf("at most %d files per capture", MaxFilesPerCapture)}
	}
	if len(in.IdempotencyKey) > 200 {
		return &ValidationError{Message: "idempotency key is too long"}
	}
	return nil
}

func validateURL(raw string) error {
	if len(raw) > MaxURLBytes {
		return &ValidationError{Message: "url is too long"}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return &ValidationError{Message: "url must be an absolute http or https URL"}
	}
	return nil
}

func cleanFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "." || name == "/" || name == "" {
		return "file"
	}
	if utf8.RuneCountInString(name) > maxFileNameRunes {
		runes := []rune(name)
		name = string(runes[:maxFileNameRunes])
	}
	return name
}

func nonEmpty(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}
