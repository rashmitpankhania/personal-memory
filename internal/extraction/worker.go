package extraction

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"personal-memory/internal/blob"
)

const batchSize = 10

type Worker struct {
	repo     *Repository
	registry *Registry
	blobs    *blob.Store
	logger   *slog.Logger
	wake     chan struct{}
	interval time.Duration
}

func NewWorker(repo *Repository, registry *Registry, blobs *blob.Store, logger *slog.Logger) *Worker {
	return &Worker{
		repo:     repo,
		registry: registry,
		blobs:    blobs,
		logger:   logger,
		wake:     make(chan struct{}, 1),
		interval: 30 * time.Second,
	}
}

func (w *Worker) Notify() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		if _, err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			w.logger.Error("extraction round failed", "err", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.wake:
		}
	}
}

func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	done := 0
	for {
		jobs, err := w.repo.Pending(ctx, w.registry, batchSize)
		if err != nil {
			return done, err
		}
		if len(jobs) == 0 {
			return done, nil
		}
		for _, job := range jobs {
			if err := ctx.Err(); err != nil {
				return done, err
			}
			if err := w.process(ctx, job); err != nil {
				return done, err
			}
			done++
		}
	}
}

func (w *Worker) process(ctx context.Context, job Job) error {
	ex, ok := w.registry.For(job.MediaType)
	if !ok {
		return w.repo.Save(ctx, Record{SHA256: job.SHA256, Extractor: noExtractor, Version: noExtractorVersion, Status: StatusUnsupported})
	}

	rec := Record{SHA256: job.SHA256, Extractor: ex.Name, Version: ex.Version}

	f, err := w.blobs.Open(job.SHA256)
	if errors.Is(err, blob.ErrNotFound) {
		rec.Status = StatusFailed
		rec.Error = ptr("original file is missing from storage")
		return w.repo.Save(ctx, rec)
	}
	if err != nil {
		return fmt.Errorf("open blob %s: %w", job.SHA256, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat blob %s: %w", job.SHA256, err)
	}

	start := time.Now()
	res, err := ex.Extract(ctx, f, info.Size())
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		rec.Status = StatusFailed
		rec.Error = ptr(err.Error())
	} else {
		rec.Status = StatusSucceeded
		if res.Content == "" {
			rec.Status = StatusEmpty
		}
		rec.Content = &res.Content
		rec.Truncated = res.Truncated
	}

	w.logger.Info("extracted",
		"sha256", job.SHA256,
		"extractor", ex.Name,
		"status", rec.Status,
		"chars", len(res.Content),
		"duration_ms", time.Since(start).Milliseconds(),
	)
	return w.repo.Save(ctx, rec)
}

func ptr(s string) *string {
	return &s
}
