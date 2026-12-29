package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	StorageDir     string
	APIToken       string
	MaxUploadBytes int64
	WebDir         string
	TesseractPath  string
	OCRLanguages   string
}

const minTokenLength = 32

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:      getenv("PM_HTTP_ADDR", "127.0.0.1:8080"),
		DatabaseURL:   getenv("PM_DATABASE_URL", "postgres://memory:memory@localhost:5433/memory?sslmode=disable"),
		StorageDir:    getenv("PM_STORAGE_DIR", "./data"),
		APIToken:      os.Getenv("PM_API_TOKEN"),
		WebDir:        os.Getenv("PM_WEB_DIR"),
		TesseractPath: getenv("PM_TESSERACT_PATH", "tesseract"),
		OCRLanguages:  getenv("PM_OCR_LANGS", "eng"),
	}

	maxMB, err := strconv.ParseInt(getenv("PM_MAX_UPLOAD_MB", "200"), 10, 64)
	if err != nil || maxMB <= 0 {
		return Config{}, fmt.Errorf("PM_MAX_UPLOAD_MB must be a positive integer")
	}
	cfg.MaxUploadBytes = maxMB << 20

	if len(cfg.APIToken) < minTokenLength {
		return Config{}, errors.New("PM_API_TOKEN must be set and at least 32 characters long")
	}

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
