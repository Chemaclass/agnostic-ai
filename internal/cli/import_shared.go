package cli

import (
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
)

// importNextStepsOff hides the post-import guidance while a command such
// as `use` runs the next steps itself. Sequential use only.
var importNextStepsOff bool

// importNextStepsPrinted records that printImportNextSteps printed its
// block. Init leaves its guidance to the import and reads this to print
// the block itself when the import had none, as `import all` has when
// it detects no tool. Sequential use only.
var importNextStepsPrinted bool

// importReportsNoChange lets the import command replace the sync steps
// with a no-change line. Init and use write other files first, so sync
// stays their next step.
var importReportsNoChange bool

// printImportNextSteps emits the post-import guidance block. It always
// suggests the sync workflow first, then surfaces up to three other
// detected CLIs as `import <name>` hints so users discover the rest of
// the migration path without rereading the docs. Sources in
// justImported, the ones this run imported, are never suggested, and
// neither is a tool whose files are already in the specs (see
// sourcesInSpecs).
func printImportNextSteps(root string, justImported ...string) {
	// A preview wrote nothing, so neither sync nor another import is next.
	if importNextStepsOff || importSandbox != "" {
		return
	}
	if importLocal != nil {
		importLocal.nextSteps = func() { printImportNextSteps(root, justImported...) }
		return
	}
	// The view guard may still put a rewritten spec back, so the block
	// waits for it: only then is "no spec changed" known.
	if importView != nil {
		importView.nextSteps = func() { printImportNextSteps(root, justImported...) }
		return
	}
	importNextStepsPrinted = true
	summaryf("\n")
	if importReportsNoChange && importSandbox == "" && importTxn != nil && !importTxn.changed() {
		summaryf("no spec changed, so sync has nothing new to write\n")
	} else {
		summaryf("next steps:\n")
		summaryf("  agnostic-ai sync --plan    # preview what changes\n")
		summaryf("  agnostic-ai sync           # write to configured targets\n")
	}

	detected, _ := detectImportSources(root)
	known := sourcesInSpecs(root)
	hints := make([]string, 0, len(detected))
	for _, d := range detected {
		if slices.Contains(justImported, d) || known[d] {
			continue
		}
		hints = append(hints, d)
	}
	if len(hints) == 0 {
		return
	}
	summaryf("\n")
	shown := hints
	extra := 0
	if len(hints) > 3 {
		shown = hints[:3]
		extra = len(hints) - 3
	}
	for _, h := range shown {
		summaryf("  also detected %s: run 'agnostic-ai import %s' to import it\n", h, h)
	}
	if extra > 0 {
		summaryf("  (and %d more detected targets)\n", extra)
	}
}

// sourcesInSpecs names the detected tools whose files hold nothing left
// to migrate, going by the ledger of the project at root: an earlier
// import read a spec from the tool's files, or a sync rendered specs for
// the tool and every file under its marker paths is one sync wrote. A
// tool with a file of its own next to the synced ones stays a hint. A
// tool file edited after its import is not noticed here; importing that
// tool by name still reads it.
func sourcesInSpecs(root string) map[string]bool {
	state := readStateFile(root)
	known := map[string]bool{}
	synced := map[string]bool{}
	for _, rec := range state.SpecFileSums {
		for _, tool := range rec.holders() {
			if rec.By == specSumByImport {
				known[tool] = true
			} else {
				synced[tool] = true
			}
		}
	}
	for tool := range synced {
		if !known[tool] && holdsOnlySyncedFiles(root, tool, state.OutputSums) {
			known[tool] = true
		}
	}
	return known
}

// markerWalkLimit bounds the files holdsOnlySyncedFiles reads the names
// of, so a tool folder that holds a large tree is not walked whole.
const markerWalkLimit = 2000

// holdsOnlySyncedFiles reports whether every file under the marker paths
// of tool is in outputs, the files the last sync recorded. A folder too
// large to check counts as holding a file of its own.
func holdsOnlySyncedFiles(root, tool string, outputs map[string]string) bool {
	seen := 0
	for _, marker := range targetMarkers[tool] {
		err := filepath.WalkDir(filepath.Join(root, marker), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if _, ok := outputs[filepath.ToSlash(rel)]; !ok {
				return fs.ErrExist
			}
			if seen++; seen > markerWalkLimit {
				return fs.ErrExist
			}
			return nil
		})
		if err != nil {
			return false
		}
	}
	return true
}

// stringSliceFromAny coerces a YAML-unmarshaled `any` value into a
// []string, dropping non-string elements. Returns nil for missing or
// non-list values.
func stringSliceFromAny(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// nonStringKeyPath names the first field of value, in sorted key order,
// that holds a map with non-string keys, or rootLabel when value itself
// is one. It returns "" when every key is a string.
func nonStringKeyPath(value any, path, rootLabel string) string {
	switch value := value.(type) {
	case map[any]any:
		if path == "" {
			return rootLabel
		}
		return path
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			next := key
			if path != "" {
				next = path + "." + key
			}
			if field := nonStringKeyPath(value[key], next, rootLabel); field != "" {
				return field
			}
		}
	case []any:
		for i, item := range value {
			if field := nonStringKeyPath(item, path+"["+strconv.Itoa(i)+"]", rootLabel); field != "" {
				return field
			}
		}
	}
	return ""
}
