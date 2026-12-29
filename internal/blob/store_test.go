package blob

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteStoresContentByHash(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	w, err := store.Write(strings.NewReader("hello"), 1024)
	if err != nil {
		t.Fatal(err)
	}

	const helloSHA256 = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if w.SHA256 != helloSHA256 || w.Size != 5 {
		t.Fatalf("got %+v", w)
	}

	f, err := store.Open(w.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, _ := io.ReadAll(f)
	if string(got) != "hello" {
		t.Fatalf("content = %q", got)
	}
}

func TestWriteSameContentTwiceKeepsOneBlob(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}

	first, err := store.Write(strings.NewReader("same"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Write(strings.NewReader("same"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("first %+v second %+v", first, second)
	}

	tmpEntries, _ := os.ReadDir(filepath.Join(root, "tmp"))
	if len(tmpEntries) != 0 {
		t.Fatalf("temp files left behind: %d", len(tmpEntries))
	}
}

func TestWriteRejectsOversizedAndEmpty(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(root)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.Write(bytes.NewReader(make([]byte, 11)), 10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized: err = %v", err)
	}
	if _, err := store.Write(bytes.NewReader(nil), 10); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty: err = %v", err)
	}

	tmpEntries, _ := os.ReadDir(filepath.Join(root, "tmp"))
	if len(tmpEntries) != 0 {
		t.Fatalf("temp files left behind: %d", len(tmpEntries))
	}
}

func TestOpenRejectsInvalidHash(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open("../../etc/passwd"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}
