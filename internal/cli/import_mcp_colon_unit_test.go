package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A spec writer that takes its file name from a spec name, such as a
// Kimi rule, names the refused file once.
func TestImportWriteFile_RefusesAColonNameWhereItNamesAStream(t *testing.T) {
	fakeWindowsDataStreams(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "deploy:prod.md")
	err := writeKimiRule(dir, "deploy:prod", "Ship it.", "")
	if !errors.Is(err, errImportDataStream) || strings.Count(err.Error(), path) != 1 {
		t.Fatalf("err = %v, want the colon refusal naming %s once", err, path)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("refused write still created the file: %v", statErr)
	}
}
