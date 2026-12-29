package extraction

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Status string

const (
	StatusSucceeded   Status = "succeeded"
	StatusEmpty       Status = "empty"
	StatusFailed      Status = "failed"
	StatusUnsupported Status = "unsupported"
)

const (
	noExtractor        = "none"
	noExtractorVersion = 1
)

type Job struct {
	SHA256    string
	MediaType string
}

type Record struct {
	SHA256    string
	Extractor string
	Version   int
	Status    Status
	Content   *string
	Truncated bool
	Error     *string
}

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Pending(ctx context.Context, registry *Registry, limit int) ([]Job, error) {
	types, names, versions := registry.mediaTypes()
	rows, err := r.pool.Query(ctx,
		`WITH current_extractor (media_type, extractor, version) AS (
		     SELECT * FROM unnest($2::text[], $3::text[], $4::int[])
		 )
		 SELECT DISTINCT ON (f.blob_sha256) f.blob_sha256, f.media_type
		 FROM capture_files f
		 LEFT JOIN current_extractor ce ON ce.media_type = f.media_type
		 WHERE NOT EXISTS (
		     SELECT 1 FROM file_extractions e
		     WHERE e.blob_sha256 = f.blob_sha256
		       AND e.extractor = coalesce(ce.extractor, $5)
		       AND e.extractor_version = coalesce(ce.version, $6)
		 )
		 ORDER BY f.blob_sha256
		 LIMIT $1`, limit, types, names, versions, noExtractor, noExtractorVersion)
	if err != nil {
		return nil, fmt.Errorf("query pending extractions: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Job, error) {
		var j Job
		err := row.Scan(&j.SHA256, &j.MediaType)
		return j, err
	})
}

func (r *Repository) Save(ctx context.Context, rec Record) error {
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate id: %w", err)
	}
	_, err = r.pool.Exec(ctx,
		`INSERT INTO file_extractions (id, blob_sha256, extractor, extractor_version, status, content, truncated, error)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (blob_sha256, extractor, extractor_version) DO NOTHING`,
		id, rec.SHA256, rec.Extractor, rec.Version, rec.Status, rec.Content, rec.Truncated, rec.Error)
	if err != nil {
		return fmt.Errorf("save extraction: %w", err)
	}
	return nil
}
