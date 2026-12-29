package capture

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"personal-memory/internal/blob"
	"personal-memory/internal/httpx"
)

const (
	defaultListLimit = 50
	maxListLimit     = 100
)

type Handler struct {
	svc            *Service
	blobs          *blob.Store
	logger         *slog.Logger
	maxUploadBytes int64
}

func NewHandler(svc *Service, blobs *blob.Store, logger *slog.Logger, maxUploadBytes int64) *Handler {
	return &Handler{svc: svc, blobs: blobs, logger: logger, maxUploadBytes: maxUploadBytes}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/captures", h.create)
	mux.HandleFunc("GET /api/captures", h.list)
	mux.HandleFunc("GET /api/captures/{id}", h.get)
	mux.HandleFunc("GET /api/files/{id}/content", h.fileContent)
	mux.HandleFunc("GET /api/search", h.search)
}

type searchResponse struct {
	Items []SearchHit `json:"items"`
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	hits, err := h.svc.Search(r.Context(), r.URL.Query().Get("q"), defaultListLimit)
	var validation *ValidationError
	if errors.As(err, &validation) {
		httpx.WriteError(w, http.StatusBadRequest, validation.Message)
		return
	}
	if err != nil {
		h.internalError(w, "search", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, searchResponse{Items: hits})
}

type listResponse struct {
	Items      []Capture  `json:"items"`
	NextBefore *uuid.UUID `json:"next_before"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	idempotencyKey := r.Header.Get("Idempotency-Key")

	if idempotencyKey != "" {
		existing, err := h.svc.FindByIdempotencyKey(ctx, idempotencyKey)
		if err == nil {
			httpx.WriteJSON(w, http.StatusOK, existing)
			return
		}
		if !errors.Is(err, ErrNotFound) {
			h.internalError(w, "find by idempotency key", err)
			return
		}
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "request body must be multipart/form-data")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.maxUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid multipart body")
		return
	}

	in, err := h.readCapture(reader)
	if err != nil {
		h.writeCreateError(w, err)
		return
	}
	in.IdempotencyKey = idempotencyKey

	c, created, err := h.svc.Create(ctx, in)
	if err != nil {
		h.writeCreateError(w, err)
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
		w.Header().Set("Location", "/api/captures/"+c.ID.String())
	}
	httpx.WriteJSON(w, status, c)
}

func (h *Handler) readCapture(reader *multipart.Reader) (NewCapture, error) {
	in := NewCapture{Source: SourceAPI}

	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return in, nil
		}
		if err != nil {
			return NewCapture{}, multipartError(err)
		}

		if part.FileName() != "" {
			if part.FormName() != "file" {
				part.Close()
				return NewCapture{}, &ValidationError{Message: "files must use the form field name \"file\""}
			}
			if len(in.Files) == MaxFilesPerCapture {
				part.Close()
				return NewCapture{}, &ValidationError{Message: fmt.Sprintf("at most %d files per capture", MaxFilesPerCapture)}
			}
			staged, err := h.svc.StageFile(part, part.FileName())
			part.Close()
			if err != nil {
				return NewCapture{}, err
			}
			in.Files = append(in.Files, staged)
			continue
		}

		value, err := readField(part)
		part.Close()
		if err != nil {
			return NewCapture{}, err
		}

		switch part.FormName() {
		case "text":
			in.Text = value
		case "url":
			in.URL = value
		case "source":
			src, ok := ParseSource(value)
			if !ok {
				return NewCapture{}, &ValidationError{Message: "unknown source"}
			}
			in.Source = src
		case "captured_at":
			t, err := time.Parse(time.RFC3339Nano, value)
			if err != nil {
				return NewCapture{}, &ValidationError{Message: "captured_at must be an RFC 3339 timestamp"}
			}
			in.CapturedAt = &t
		default:
			return NewCapture{}, &ValidationError{Message: fmt.Sprintf("unknown field %q", part.FormName())}
		}
	}
}

func multipartError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || errors.Is(err, multipart.ErrMessageTooLarge) {
		return err
	}
	return &ValidationError{Message: "invalid multipart body"}
}

func readField(part *multipart.Part) (string, error) {
	b, err := io.ReadAll(io.LimitReader(part, MaxTextBytes+1))
	if err != nil {
		return "", multipartError(err)
	}
	if len(b) > MaxTextBytes {
		return "", &ValidationError{Message: fmt.Sprintf("field %q is too long", part.FormName())}
	}
	return string(b), nil
}

func (h *Handler) writeCreateError(w http.ResponseWriter, err error) {
	var validation *ValidationError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &validation):
		httpx.WriteError(w, http.StatusBadRequest, validation.Message)
	case errors.As(err, &tooLarge), errors.Is(err, blob.ErrTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "upload is too large")
	case errors.Is(err, blob.ErrEmpty):
		httpx.WriteError(w, http.StatusBadRequest, "file is empty")
	case errors.Is(err, ErrUnsupportedMediaType):
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "file type is not supported")
	case errors.Is(err, multipart.ErrMessageTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "multipart headers are too large")
	default:
		h.internalError(w, "create capture", err)
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	limit := defaultListLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxListLimit {
			httpx.WriteError(w, http.StatusBadRequest, fmt.Sprintf("limit must be between 1 and %d", maxListLimit))
			return
		}
		limit = n
	}

	var before *uuid.UUID
	if v := q.Get("before"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "before must be a capture id")
			return
		}
		before = &id
	}

	items, err := h.svc.List(r.Context(), before, limit)
	if err != nil {
		h.internalError(w, "list captures", err)
		return
	}

	resp := listResponse{Items: items}
	if len(items) == limit {
		resp.NextBefore = &items[len(items)-1].ID
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "capture not found")
		return
	}

	c, err := h.svc.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "capture not found")
		return
	}
	if err != nil {
		h.internalError(w, "get capture", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handler) fileContent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "file not found")
		return
	}

	f, err := h.svc.GetFile(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		h.internalError(w, "get file", err)
		return
	}

	content, err := h.blobs.Open(f.SHA256)
	if err != nil {
		h.internalError(w, "open blob", err)
		return
	}
	defer content.Close()

	info, err := content.Stat()
	if err != nil {
		h.internalError(w, "stat blob", err)
		return
	}

	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": f.FileName})
	if disposition == "" {
		disposition = "attachment"
	}

	header := w.Header()
	header.Set("Content-Type", f.MediaType)
	header.Set("Content-Disposition", disposition)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	header.Set("Cache-Control", "private, max-age=31536000, immutable")
	header.Set("ETag", `"`+f.SHA256+`"`)
	http.ServeContent(w, r, "", info.ModTime(), content)
}

func (h *Handler) internalError(w http.ResponseWriter, op string, err error) {
	h.logger.Error(op, "err", err)
	httpx.WriteError(w, http.StatusInternalServerError, "internal error")
}
