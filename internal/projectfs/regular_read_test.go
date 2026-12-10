package projectfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadRegularFile_StopsAtTheLimit(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, n int) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.Repeat("a", n)), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if data, err := ReadRegularFile(write("at", 10), 10); err != nil || len(data) != 10 {
		t.Fatalf("a file at the limit reads: %d bytes, %v", len(data), err)
	}
	_, err := ReadRegularFile(write("over", 11), 10)
	if big, ok := errors.AsType[*FileTooLargeError](err); !ok || big.Size != 11 || big.Limit != 10 || !big.Exact {
		t.Fatalf("a file one byte over: got %v", err)
	}
	if data, err := ReadRegularFile(write("any", 5000), 0); err != nil || len(data) != 5000 {
		t.Fatalf("no limit reads it all: %d bytes, %v", len(data), err)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

// A file can grow after its size was read, so the read itself is bounded.
func TestReadLimited_StopsOneByteOverForAnEndlessReader(t *testing.T) {
	data, err := readLimited(endless{}, 10)
	if big, ok := errors.AsType[*FileTooLargeError](err); !ok || big.Size != 11 || big.Exact {
		t.Fatalf("want a lower bound of one byte over the limit, got %d bytes, %v", len(data), err)
	}
}
