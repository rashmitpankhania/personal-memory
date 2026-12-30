package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"personal-memory/internal/blob"
	"personal-memory/internal/capture"
	"personal-memory/internal/config"
	"personal-memory/internal/database"
	"personal-memory/internal/extraction"
	"personal-memory/internal/httpx"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := database.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}

	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	blobs, err := blob.NewStore(cfg.StorageDir)
	if err != nil {
		return err
	}

	ocr, err := extraction.NewOCR(ctx, cfg.TesseractPath, cfg.OCRLanguages)
	if err != nil {
		logger.Info("OCR disabled", "reason", err.Error())
	} else {
		logger.Info("OCR enabled", "tesseract", ocr.Version, "languages", cfg.OCRLanguages, "heic", ocr.SupportsHEIF(), "scanned_pdf", ocr.SupportsScannedPDF())
	}

	worker := extraction.NewWorker(extraction.NewRepository(pool), extraction.NewRegistry(ocr), blobs, logger)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(ctx)
	}()
	defer func() {
		stop()
		<-workerDone
	}()

	svc := capture.NewService(capture.NewRepository(pool), blobs, cfg.MaxUploadBytes, worker.Notify)

	api := http.NewServeMux()
	capture.NewHandler(svc, blobs, logger, cfg.MaxUploadBytes).Register(api)

	root := http.NewServeMux()
	root.HandleFunc("GET /health", health(pool))
	root.Handle("/api/", httpx.BearerAuth(cfg.APIToken, api))
	if cfg.WebDir != "" {
		root.Handle("/", http.FileServer(http.Dir(cfg.WebDir)))
		logger.Info("serving web app", "dir", cfg.WebDir)
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpx.Recoverer(logger, httpx.RequestLogger(logger, root)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Minute,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.HTTPAddr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func health(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}
