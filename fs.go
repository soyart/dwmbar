package dwmbar

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func ReadFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func FindFirstMatch(pattern string) string {
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return ""
	}
	return matches[0]
}

func FindAllMatches(pattern string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	return matches
}

const fileReaderBufSize = 128

// FileOpenReader opens a file, and keeps reading from it at offset=0.
// [FileOpenReader.Read] behavior is like [ReadFile]: spaces are trimmed.
// It does have its own lifecycle, at the end of which file is closed.
type FileOpenReader struct {
	path string

	mu     sync.Mutex
	file   *os.File
	closed bool
}

// NewFileOpenReader returns a new [FileOpenReader] that lives as long as ctx does.
func NewFileOpenReader(ctx context.Context, path string) *FileOpenReader {
	r := &FileOpenReader{path: path}
	context.AfterFunc(ctx, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		// Only set on context done. Will block subsequent reads.
		r.closed = true
		r.closeFileNoMutex()
	})
	return r
}

// Read returns what the file has now, with surrounding spaces trimmed.
//
// If it fails, the next Read reopens the file, so it recovers when the file comes back.
// After the reader is closed, Read returns [os.ErrClosed].
func (r *FileOpenReader) Read() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed { // Closed after ctx canceled
		return "", fmt.Errorf("read %s: %w", r.path, os.ErrClosed)
	}
	if r.file == nil {
		file, err := os.Open(r.path)
		if err != nil {
			return "", err
		}
		r.file = file
	}

	// Reading from offset 0 makes sysfs produce a new value
	//
	// We expect ReadAt to return io.EOF, as in, the file was read in full.
	// If no error at all, then ReadAt never reached EOF, and our read is missing data.
	var buf [fileReaderBufSize]byte
	n, err := r.file.ReadAt(buf[:], 0)
	if err == nil { // buf is full, so there may be more
		err = fmt.Errorf("read %s: file has %d bytes or more", r.path, len(buf))
	}
	if err != io.EOF { // Other errors = close this file
		r.closeFileNoMutex()
		return "", err
	}
	return strings.TrimSpace(string(buf[:n])), nil
}

// closeFileNoMutex must be called with r.mu held
func (r *FileOpenReader) closeFileNoMutex() {
	if r.file != nil {
		r.file.Close()
		r.file = nil
	}
}
