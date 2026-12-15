package importer

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestReadOpencodeProjectConfig_RejectsDataAfterObject(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".opencode", "opencode.jsonc")
	writeFile(t, path, "{}\nnull\n")

	im := newDefaultImportTestImporter()
	_, err := im.ReadOpencodeProjectConfig(root)
	if err == nil || !strings.Contains(err.Error(), "unexpected data after configuration object") || !strings.Contains(err.Error(), path) {
		t.Errorf("readOpencodeProjectConfig = %v, want the invalid file and trailing data error", err)
	}
}
