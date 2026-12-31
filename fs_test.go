package dwmbar

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func expectRead(t *testing.T, r *FileOpenReader, expected string) {
	t.Helper()
	actual, err := r.Read()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if actual != expected {
		t.Fatalf("got '%s', expected '%s'", actual, expected)
	}
}

func TestFileReaderRereadsSameFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "value")
	writeFile(t, path, "47125\n")
	r := NewFileOpenReader(t.Context(), path)

	expectRead(t, r, "47125")
	file := r.file
	writeFile(t, path, "9\n") // shorter: nothing should be left from the last read
	expectRead(t, r, "9")
	writeFile(t, path, "")
	expectRead(t, r, "")
	if r.file != file {
		t.Error("file was reopened")
	}
}

func TestFileReaderRecovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "value")
	r := NewFileOpenReader(t.Context(), path)

	if _, err := r.Read(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got error '%v', expected not exist", err)
	}
	writeFile(t, path, "1\n")
	expectRead(t, r, "1")

	r.file.Close() // make the next read fail, as when a device is gone
	if _, err := r.Read(); err == nil {
		t.Fatal("expected error")
	}
	expectRead(t, r, "1")
}

func TestFileReaderSizeLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "value")
	r := NewFileOpenReader(t.Context(), path)

	longest := strings.Repeat("x", fileReaderBufSize-1)
	writeFile(t, path, longest)
	expectRead(t, r, longest)

	writeFile(t, path, longest+"x")
	if _, err := r.Read(); err == nil {
		t.Fatal("expected error")
	}
}

func TestFileReaderClosesWithContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "value")
	writeFile(t, path, "1\n")

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		r := NewFileOpenReader(ctx, path)
		expectRead(t, r, "1")
		file := r.file

		cancel()
		synctest.Wait()
		if err := file.Close(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("file was left open: closing it again returned '%v'", err)
		}
		if _, err := r.Read(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("got error '%v', expected closed", err)
		}
		if r.file != nil {
			t.Error("Read reopened the file after close")
		}
	})
}

// Meant for -race
func TestFileReaderConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "value")
	writeFile(t, path, "1\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := NewFileOpenReader(ctx, path)

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 500 {
				if i == 0 && j == 250 {
					cancel()
				}
				v, err := r.Read()
				if err != nil && !errors.Is(err, os.ErrClosed) {
					t.Errorf("unexpected error: %v", err)
				}
				if err == nil && v != "1" {
					t.Errorf("got '%s', expected '1'", v)
				}
			}
		})
	}
	wg.Wait()
}

func BenchmarkFileOpenReader(b *testing.B) {
	const path = "./go.mod"
	b.Run("os.ReadFile", func(b *testing.B) {
		for b.Loop() {
			os.ReadFile(path)
		}
	})
	b.Run("FileOpenReader", func(b *testing.B) {
		r := NewFileOpenReader(b.Context(), path)
		for b.Loop() {
			r.Read()
		}
	})
}
