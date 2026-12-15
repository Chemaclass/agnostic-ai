package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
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
		if !importedMCPFile(cfg, f.path, imported) {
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

// importedMCPFile reports whether one of the imported tools has an
// importer that reads the whole MCP file at path. It knows the paths
// mcpKeepStep does: the fixed ones, and Antigravity's file, which
// outputs.antigravity.mcp-file can move onto another tool's fixed path.
func importedMCPFile(cfg *config.Config, path string, imported []string) bool {
	if slices.Contains(imported, importer.McpFileImporters[filepath.ToSlash(path)]) {
		return true
	}
	return slices.Contains(imported, "antigravity") && sameFileOnDisk(path, importer.AntigravityMCPFileFromCfg(cfg))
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
// compare by their text, so no precision is lost. A document that names
// a key twice in one object equals nothing: decoding keeps the last
// value only, so the comparison would not see the first. Nor does one
// with text that is not valid Unicode, which decoding replaces.
func sameJSONDocument(a, b []byte) bool {
	decode := func(data []byte) (any, bool) {
		if !utf8.Valid(data) || hasSurrogateEscape(data) || repeatsJSONKey(data) {
			return nil, false
		}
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

// hasSurrogateEscape reports whether data holds a \uD800 to \uDFFF
// escape. Decoding turns an unpaired one into U+FFFD, so the text it
// stood for would be lost. A valid pair counts too: telling them apart
// is not worth a wrong answer.
func hasSurrogateEscape(data []byte) bool {
	for i := 0; i+3 < len(data); i++ {
		if data[i] == '\\' && data[i+1] == 'u' && (data[i+2] == 'd' || data[i+2] == 'D') && strings.IndexByte("89abcdefABCDEF", data[i+3]) >= 0 {
			return true
		}
	}
	return false
}

// repeatsJSONKey reports whether an object at any depth of data names a
// key twice. Data that does not parse counts as doing so.
func repeatsJSONKey(data []byte) bool {
	// Each open object has its keys, and whether a key comes next. An
	// array has nil keys.
	type frame struct {
		keys    map[string]bool
		wantKey bool
	}
	var open []frame
	// valueDone marks a value of the enclosing object as read.
	valueDone := func() {
		if n := len(open); n > 0 && open[n-1].keys != nil {
			open[n-1].wantKey = true
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return len(open) > 0
		}
		if err != nil {
			return true
		}
		switch delim, _ := tok.(json.Delim); delim {
		case '{':
			open = append(open, frame{keys: map[string]bool{}, wantKey: true})
			continue
		case '[':
			open = append(open, frame{})
			continue
		case '}', ']':
			open = open[:len(open)-1]
			valueDone()
			continue
		}
		top := len(open) - 1
		if top < 0 || open[top].keys == nil || !open[top].wantKey {
			valueDone()
			continue
		}
		key, _ := tok.(string)
		if open[top].keys[key] {
			return true
		}
		open[top].keys[key] = true
		open[top].wantKey = false
	}
}
