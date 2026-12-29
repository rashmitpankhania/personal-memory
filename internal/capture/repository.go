package capture

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const captureColumns = `id, source, text_content, url, captured_at, received_at`

func (r *Repository) Create(ctx context.Context, c Capture, idempotencyKey *string) (Capture, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Capture{}, false, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	for _, f := range c.Files {
		_, err := tx.Exec(ctx,
			`INSERT INTO blobs (sha256, size_bytes) VALUES ($1, $2) ON CONFLICT (sha256) DO NOTHING`,
			f.SHA256, f.SizeBytes)
		if err != nil {
			return Capture{}, false, fmt.Errorf("insert blob: %w", err)
		}
	}

	err = tx.QueryRow(ctx,
		`INSERT INTO captures (id, source, text_content, url, idempotency_key, captured_at)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (idempotency_key) DO NOTHING
		 RETURNING received_at`,
		c.ID, c.Source, c.Text, c.URL, idempotencyKey, c.CapturedAt,
	).Scan(&c.ReceivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		tx.Rollback(ctx)
		existing, err := r.FindByIdempotencyKey(ctx, *idempotencyKey)
		return existing, false, err
	}
	if err != nil {
		return Capture{}, false, fmt.Errorf("insert capture: %w", err)
	}

	for _, f := range c.Files {
		_, err := tx.Exec(ctx,
			`INSERT INTO capture_files (id, capture_id, position, blob_sha256, file_name, media_type)
			 VALUES ($1, $2, $3, $4, $5, $6)`,
			f.ID, c.ID, f.Position, f.SHA256, f.FileName, f.MediaType)
		if err != nil {
			return Capture{}, false, fmt.Errorf("insert capture file: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Capture{}, false, fmt.Errorf("commit: %w", err)
	}
	c.ReceivedAt = c.ReceivedAt.UTC()
	return c, true, nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (Capture, error) {
	return r.getOne(ctx, `SELECT `+captureColumns+` FROM captures WHERE id = $1`, id)
}

func (r *Repository) FindByIdempotencyKey(ctx context.Context, key string) (Capture, error) {
	return r.getOne(ctx, `SELECT `+captureColumns+` FROM captures WHERE idempotency_key = $1`, key)
}

func (r *Repository) List(ctx context.Context, before *uuid.UUID, limit int) ([]Capture, error) {
	query := `SELECT ` + captureColumns + ` FROM captures ORDER BY id DESC LIMIT $1`
	args := []any{limit}
	if before != nil {
		query = `SELECT ` + captureColumns + ` FROM captures WHERE id < $2 ORDER BY id DESC LIMIT $1`
		args = append(args, *before)
	}

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list captures: %w", err)
	}
	captures, err := pgx.CollectRows(rows, scanCapture)
	if err != nil {
		return nil, fmt.Errorf("scan captures: %w", err)
	}
	if err := r.attachFiles(ctx, captures); err != nil {
		return nil, err
	}
	return captures, nil
}

func (r *Repository) GetFile(ctx context.Context, id uuid.UUID) (File, error) {
	rows, err := r.pool.Query(ctx, fileQuery+` WHERE f.id = $1`, id)
	if err != nil {
		return File{}, fmt.Errorf("get file: %w", err)
	}
	f, err := pgx.CollectExactlyOneRow(rows, scanFile)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return f, err
}

func (r *Repository) getOne(ctx context.Context, query string, arg any) (Capture, error) {
	rows, err := r.pool.Query(ctx, query, arg)
	if err != nil {
		return Capture{}, fmt.Errorf("get capture: %w", err)
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCapture)
	if errors.Is(err, pgx.ErrNoRows) {
		return Capture{}, ErrNotFound
	}
	if err != nil {
		return Capture{}, fmt.Errorf("scan capture: %w", err)
	}

	captures := []Capture{c}
	if err := r.attachFiles(ctx, captures); err != nil {
		return Capture{}, err
	}
	return captures[0], nil
}

const fileQuery = `SELECT f.id, f.capture_id, f.position, f.blob_sha256, f.file_name, f.media_type, b.size_bytes,
		coalesce(x.status, 'pending'), x.extractor
	FROM capture_files f
	JOIN blobs b ON b.sha256 = f.blob_sha256
	LEFT JOIN LATERAL (
		SELECT e.status, e.extractor FROM file_extractions e
		WHERE e.blob_sha256 = f.blob_sha256
		ORDER BY e.created_at DESC
		LIMIT 1
	) x ON true`

func (r *Repository) attachFiles(ctx context.Context, captures []Capture) error {
	if len(captures) == 0 {
		return nil
	}

	ids := make([]string, len(captures))
	index := make(map[uuid.UUID]int, len(captures))
	for i := range captures {
		ids[i] = captures[i].ID.String()
		index[captures[i].ID] = i
		captures[i].Files = []File{}
	}

	rows, err := r.pool.Query(ctx, fileQuery+` WHERE f.capture_id = ANY($1::uuid[]) ORDER BY f.capture_id, f.position`, ids)
	if err != nil {
		return fmt.Errorf("list files: %w", err)
	}
	files, err := pgx.CollectRows(rows, scanFile)
	if err != nil {
		return fmt.Errorf("scan files: %w", err)
	}
	for _, f := range files {
		i := index[f.CaptureID]
		captures[i].Files = append(captures[i].Files, f)
	}
	return nil
}

func scanCapture(row pgx.CollectableRow) (Capture, error) {
	var c Capture
	err := row.Scan(&c.ID, &c.Source, &c.Text, &c.URL, &c.CapturedAt, &c.ReceivedAt)
	c.CapturedAt = c.CapturedAt.UTC()
	c.ReceivedAt = c.ReceivedAt.UTC()
	return c, err
}

func scanFile(row pgx.CollectableRow) (File, error) {
	var f File
	err := row.Scan(&f.ID, &f.CaptureID, &f.Position, &f.SHA256, &f.FileName, &f.MediaType, &f.SizeBytes, &f.ExtractionStatus, &f.Extractor)
	return f, err
}

const (
	SnippetStart = string(rune(0xE000))
	SnippetStop  = string(rune(0xE001))
)

var headlineOptions = `StartSel="` + SnippetStart + `", StopSel="` + SnippetStop + `", MaxWords=30, MinWords=12, MaxFragments=2, FragmentDelimiter=" … "`

const MinSubstringQueryRunes = 3

const searchQuery = `
WITH q AS (SELECT websearch_to_tsquery('english', $1) AS query),
hits AS (
    SELECT c.id AS capture_id,
           false AS substring_only,
           ts_rank(c.search_vector, q.query) AS rank,
           NULL::text AS file_name,
           ts_headline('english', left(coalesce(c.text_content, '') || ' ' || coalesce(c.url, ''), 300000), q.query, $3) AS snippet
    FROM captures c CROSS JOIN q
    WHERE c.search_vector @@ q.query
  UNION ALL
    SELECT f.capture_id,
           false,
           ts_rank(e.search_vector, q.query),
           f.file_name,
           ts_headline('english', left(e.content, 300000), q.query, $3)
    FROM file_extractions e
    JOIN capture_files f ON f.blob_sha256 = e.blob_sha256
    CROSS JOIN q
    WHERE e.status = 'succeeded' AND e.search_vector @@ q.query
  UNION ALL
    SELECT c.id,
           true,
           0,
           NULL,
           substr(d.doc, greatest(strpos(lower(d.doc), lower($5::text)) - 80, 1), 200 + length($5::text))
    FROM captures c
    CROSS JOIN LATERAL (SELECT coalesce(c.text_content, '') || ' ' || coalesce(c.url, '') AS doc) d
    WHERE $6::boolean AND (c.text_content ILIKE $4::text OR c.url ILIKE $4::text)
  UNION ALL
    SELECT f.capture_id,
           true,
           0,
           f.file_name,
           substr(e.content, greatest(strpos(lower(e.content), lower($5::text)) - 80, 1), 200 + length($5::text))
    FROM file_extractions e
    JOIN capture_files f ON f.blob_sha256 = e.blob_sha256
    WHERE $6::boolean AND e.status = 'succeeded' AND e.content ILIKE $4::text
),
best AS (
    SELECT DISTINCT ON (capture_id) capture_id, substring_only, rank, file_name, snippet
    FROM hits
    ORDER BY capture_id, substring_only, rank DESC
)
SELECT capture_id, substring_only, rank, file_name, snippet
FROM best
ORDER BY substring_only, rank DESC, capture_id DESC
LIMIT $2`

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *Repository) Search(ctx context.Context, query string, limit int) ([]SearchHit, error) {
	pattern := "%" + likeEscaper.Replace(query) + "%"
	substring := utf8.RuneCountInString(query) >= MinSubstringQueryRunes

	rows, err := r.pool.Query(ctx, searchQuery, query, limit, headlineOptions, pattern, query, substring)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	hits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SearchHit, error) {
		var h SearchHit
		var substringOnly bool
		err := row.Scan(&h.Capture.ID, &substringOnly, &h.Rank, &h.MatchedFile, &h.Snippet)
		if substringOnly {
			h.Snippet = markSubstring(strings.TrimSpace(h.Snippet), query)
		}
		return h, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan search hits: %w", err)
	}
	if len(hits) == 0 {
		return hits, nil
	}

	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.Capture.ID.String()
	}
	rows, err = r.pool.Query(ctx, `SELECT `+captureColumns+` FROM captures WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("load search captures: %w", err)
	}
	captures, err := pgx.CollectRows(rows, scanCapture)
	if err != nil {
		return nil, fmt.Errorf("scan search captures: %w", err)
	}
	if err := r.attachFiles(ctx, captures); err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]Capture, len(captures))
	for _, c := range captures {
		byID[c.ID] = c
	}
	for i := range hits {
		hits[i].Capture = byID[hits[i].Capture.ID]
	}
	return hits, nil
}

func markSubstring(snippet, query string) string {
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil {
		return snippet
	}
	return re.ReplaceAllStringFunc(snippet, func(m string) string {
		return SnippetStart + m + SnippetStop
	})
}
