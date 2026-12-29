package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

var (
	ErrTooLarge = errors.New("blob exceeds size limit")
	ErrEmpty    = errors.New("blob is empty")
	ErrNotFound = errors.New("blob not found")
)

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Store struct {
	blobDir string
	tmpDir  string
}

type Written struct {
	SHA256 string
	Size   int64
}

func NewStore(root string) (*Store, error) {
	s := &Store{
		blobDir: filepath.Join(root, "blobs"),
		tmpDir:  filepath.Join(root, "tmp"),
	}
	for _, dir := range []string{s.blobDir, s.tmpDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return s, nil
}

func (s *Store) Write(r io.Reader, maxBytes int64) (Written, error) {
	tmp, err := os.CreateTemp(s.tmpDir, "upload-*")
	if err != nil {
		return Written{}, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			tmp.Close()
			os.Remove(tmpPath)
		}
	}()

	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(r, maxBytes+1))
	if err != nil {
		return Written{}, fmt.Errorf("write temp file: %w", err)
	}
	if n > maxBytes {
		return Written{}, ErrTooLarge
	}
	if n == 0 {
		return Written{}, ErrEmpty
	}
	if err := tmp.Sync(); err != nil {
		return Written{}, fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return Written{}, fmt.Errorf("close temp file: %w", err)
	}

	sum := hex.EncodeToString(hash.Sum(nil))
	final := s.path(sum)

	if _, err := os.Stat(final); err == nil {
		os.Remove(tmpPath)
		committed = true
		return Written{SHA256: sum, Size: n}, nil
	}

	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return Written{}, fmt.Errorf("create blob dir: %w", err)
	}
	if err := os.Rename(tmpPath, final); err != nil {
		return Written{}, fmt.Errorf("move blob into place: %w", err)
	}
	committed = true
	return Written{SHA256: sum, Size: n}, nil
}

func (s *Store) Open(sum string) (*os.File, error) {
	if !sha256Pattern.MatchString(sum) {
		return nil, ErrNotFound
	}
	f, err := os.Open(s.path(sum))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

func (s *Store) path(sum string) string {
	return filepath.Join(s.blobDir, sum[:2], sum)
}
