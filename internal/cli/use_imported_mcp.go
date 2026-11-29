package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// withoutImportedMCPFiles drops the unledgered MCP files whose importer
// ran in this same run, among imported, and whose JSON on disk equals the
// JSON the sync is about to write. Such a write changes spacing and key
// order only, so it replaces no hand edit and needs no backup. A file
// the import read in another form, or one that holds comments, stays.
func withoutImportedMCPFiles(files []unledgeredMCPFile, renders *targetRenders, cfg *config.Config, targets, imported []string) []unledgeredMCPFile {
	if len(imported) == 0 || len(files) == 0 {
		return files
	}
	cfg = cfg.WithAdditionalTargets(targets...)
	return slices.DeleteFunc(slices.Clone(files), func(f unledgeredMCPFile) bool {
		if !slices.Contains(imported, mcpFileImporters[filepath.ToSlash(f.path)]) {
			return false
		}
		adapter, err := adapters.Resolve(f.target)
		if err != nil {
			return false
		}
		for _, r := range renders.capture(adapter, cfg).files {
			if r.Path != f.path {
				continue
			}
			onDisk, err := os.ReadFile(f.path)
			return err == nil && sameJSONDocument(onDisk, []byte(r.Content))
		}
		return false
	})
}

// sameJSONDocument reports whether a and b hold the same JSON value. Numbers
// compare by their text, so no precision is lost.
func sameJSONDocument(a, b []byte) bool {
	decode := func(data []byte) (any, bool) {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var v any
		if dec.Decode(&v) != nil || dec.More() {
			return nil, false
		}
		return v, true
	}
	va, ok := decode(a)
	if !ok {
		return false
	}
	vb, ok := decode(b)
	return ok && reflect.DeepEqual(va, vb)
}
