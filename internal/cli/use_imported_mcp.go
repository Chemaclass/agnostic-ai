package cli

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// afterImportedMCPComparison, when a test sets it, runs after the file
// at path compared equal and before the sync writes it.
var afterImportedMCPComparison func(path string)

// importedMCPBaselines returns the unledgered MCP files whose importer
// ran in this same run, among imported, and whose JSON on disk equals the
// JSON the sync is about to write, each with the sum of the bytes that
// were compared. Writing over those bytes changes spacing and key order
// only, so it replaces no hand edit. A file the import read in another
// form, or one that holds comments, is not returned. Neither is a path
// several targets render differently: which render the sync writes is
// settled later, so the file keeps its backup.
func importedMCPBaselines(files []unledgeredMCPFile, renders *targetRenders, cfg *config.Config, targets, imported []string) map[string]string {
	if len(imported) == 0 || len(files) == 0 {
		return nil
	}
	cfg = cfg.WithAdditionalTargets(targets...)
	baselines := map[string]string{}
	for _, f := range files {
		if !slices.Contains(imported, mcpFileImporters[filepath.ToSlash(f.path)]) {
			continue
		}
		content, ok := onlyRenderOf(renders, cfg, f.path)
		if !ok {
			continue
		}
		onDisk, err := os.ReadFile(f.path)
		if err != nil || !sameJSONDocument(onDisk, []byte(content)) {
			continue
		}
		baselines[f.path] = adapters.ContentSum(string(onDisk))
		if afterImportedMCPComparison != nil {
			afterImportedMCPComparison(f.path)
		}
	}
	return baselines
}

// onlyRenderOf returns the content every target of cfg renders for
// path, when they all render the same bytes as a whole file. With
// renders that differ, or a merged write among them, it reports false.
func onlyRenderOf(renders *targetRenders, cfg *config.Config, path string) (string, bool) {
	content, found := "", false
	for _, t := range cfg.Targets {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		for _, r := range renders.capture(adapter, cfg).files {
			if !sameFileOnDisk(r.Path, path) {
				continue
			}
			if r.Merged || found && r.Content != content {
				return "", false
			}
			content, found = r.Content, true
		}
	}
	return content, found
}

// trustingImportedMCPFiles makes the edit guard compare each path in
// baselines with the sum of the bytes `use` compared, in place of the
// marker that counts any bytes as an edit. The write keeps a backup and
// reports an edit only when the file changed after the comparison.
func (g editGuard) trustingImportedMCPFiles(baselines map[string]string) editGuard {
	if len(baselines) == 0 {
		return g
	}
	sums := make(map[string]string, len(g.sums)+len(baselines))
	maps.Copy(sums, g.sums)
	maps.Copy(sums, baselines)
	g.sums = sums
	return g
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
