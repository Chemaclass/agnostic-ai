package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSized(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("a", size)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Each reader takes a file of exactly the cap and refuses one byte more,
// naming the file, its size and the limit.
func TestReaders_HoldAFileToTheCap(t *testing.T) {
	readers := map[string]func(root, path string) ([]byte, error){
		"ReadLinkedFile":   func(root, path string) ([]byte, error) { return ReadLinkedFile(path, root) },
		"ReadConfigFile":   ReadConfigFile,
		"ReadImportedFile": func(root, path string) ([]byte, error) { return ReadImportedFile(path, root) },
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			ok := filepath.Join(root, "ok.md")
			writeSized(t, ok, MaxFileBytes)
			if data, err := read(root, ok); err != nil || len(data) != MaxFileBytes {
				t.Fatalf("a file of exactly the cap must read: %d bytes, %v", len(data), err)
			}
			big := filepath.Join(root, "big.md")
			writeSized(t, big, MaxFileBytes+1)
			_, err := read(root, big)
			if err == nil {
				t.Fatal("a file one byte over the cap must be refused")
			}
			for _, want := range []string{big, "8388609", "8388608"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q should name %q", err, want)
				}
			}
		})
	}
}

func TestReadImportedFile_HoldsAFileOutsideTheProjectToTheCap(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	big := filepath.Join(outside, "big.md")
	writeSized(t, big, MaxFileBytes+1)
	// A file outside every work tree must be allowed before it is read.
	writeFile(t, filepath.Join(root, LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(outside)+"]\n")
	if _, err := ReadImportedFile(big, root); err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a size refusal, got %v", err)
	}
}
