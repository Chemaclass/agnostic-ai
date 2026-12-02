package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCompanionSharePrimitivesMatch(t *testing.T) {
	dir := filepath.Join("..", "..", "companion", "internal", "atomicfile")
	for _, name := range []string{"share_other.go", "share_windows.go"} {
		original, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		mirror := filepath.Join(dir, name)
		copied, err := os.ReadFile(mirror)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(original, copied) {
			t.Errorf("%s differs from %s", mirror, name)
		}
	}
}
