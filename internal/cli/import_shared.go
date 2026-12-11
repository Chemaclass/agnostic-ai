package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// importNextSteps is what a command decided about the closing next
// steps block, and whether an import printed it. The command puts it on
// the preview access, and each run built from that access carries it.
type importNextSteps struct {
	// off hides the block while a command such as `use` runs the next
	// steps itself.
	off bool
	// reportsNoChange replaces the sync steps with a no-change line. Init
	// and use write other files first, so sync stays their next step.
	reportsNoChange bool
	// printed lets init print the block itself when the import had none,
	// as `import all` has when it detects no tool.
	printed bool
}

func (im importer) skipAppliedPackMCPs(path, container string, data []byte) (map[string]bool, error) {
	view := im.guardScope().view
	if view == nil || view.appliedPacks == nil {
		return nil, nil
	}
	return view.appliedPacks.SkipMCPs(path, container, data)
}

func (im importer) skipAppliedPackSkill(path string) (bool, error) {
	view := im.guardScope().view
	if view == nil || view.appliedPacks == nil {
		return false, nil
	}
	return view.appliedPacks.SkipSkill(path)
}

// printImportNextSteps emits the post-import guidance block. It always
// suggests the sync workflow first, then surfaces up to three other
// detected CLIs as `import <name>` hints so users discover the rest of
// the migration path without rereading the docs. Sources in
// justImported, the ones this run imported, are never suggested, and
// neither is a tool whose files are already in the specs (see
// sourcesInSpecs).
func (im importer) printImportNextSteps(root string, justImported ...string) {
	steps := im.nextSteps()
	// A preview wrote nothing, so neither sync nor another import is next.
	if steps.off || im.files.IsPreview() {
		return
	}
	if local := im.guardScope().local; local != nil {
		local.nextSteps = func(parent importer) { parent.printImportNextSteps(root, justImported...) }
		return
	}
	// The view guard may still put a rewritten spec back, so the block
	// waits for it: only then is "no spec changed" known.
	if view := im.guardScope().view; view != nil {
		view.nextSteps = func(parent importer) { parent.printImportNextSteps(root, justImported...) }
		return
	}
	steps.printed = true
	out := im.output()
	out.Summaryf("\n")
	if txn := im.transaction(); steps.reportsNoChange && txn != nil && !txn.changed() {
		out.Summaryf("no spec changed, so sync has nothing new to write\n")
	} else {
		out.Summaryf("next steps:\n")
		out.Summaryf("  agnostic-ai sync --plan    # preview what changes\n")
		out.Summaryf("  agnostic-ai sync           # write to configured targets\n")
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
	out.Summaryf("\n")
	shown := hints
	extra := 0
	if len(hints) > 3 {
		shown = hints[:3]
		extra = len(hints) - 3
	}
	for _, h := range shown {
		out.Summaryf("  also detected %s: run 'agnostic-ai import %s' to import it\n", h, h)
	}
	if extra > 0 {
		out.Summaryf("  (and %d more detected targets)\n", extra)
	}
}

// sourcesInSpecs names the detected tools whose files hold nothing left
// to migrate, going by the ledger of the project at root: an earlier
// import read a spec from the tool's files, or a sync rendered specs for
// the tool, and every file under its marker paths still holds what the
// last sync wrote there or what the last import of the tool found. A
// file edited or added since keeps the tool a hint. A ledger from before
// import recorded the files it found trusts an imported tool's own
// files, as it did then.
func sourcesInSpecs(root string) map[string]bool {
	state := ledger.ReadStateFile(root)
	outputs := ledger.Respelled(state.OutputSums, filepath.ToSlash, func(path string, sums []string) string {
		return ledger.MatchingSum(root, path, sums)
	})
	byImport := map[string]bool{}
	synced := map[string]bool{}
	for _, rec := range state.SpecFileSums {
		for _, tool := range rec.Holders() {
			if rec.By == ledger.SpecSumByImport {
				byImport[tool] = true
			} else {
				synced[tool] = true
			}
		}
	}
	known := map[string]bool{}
	for _, tool := range slices.Concat(slices.Collect(maps.Keys(byImport)), slices.Collect(maps.Keys(synced))) {
		if _, done := known[tool]; done {
			continue
		}
		imports, recorded := state.ImportedFiles[tool]
		trustOwn := byImport[tool] && !recorded
		known[tool] = holdsNothingNew(root, tool, outputs, imports, trustOwn)
	}
	return known
}

// markerWalkLimit bounds the files holdsNothingNew and importedToolFiles
// read, so a tool folder that holds a large tree is not walked whole.
const markerWalkLimit = 2000

// holdsNothingNew reports whether every file under the marker paths of
// tool holds the bytes the last sync wrote there (outputs) or the bytes
// the last import of the tool found (imports). With trustOwn, a file
// sync never wrote counts as read. A folder too large to check counts as
// holding something new.
func holdsNothingNew(root, tool string, outputs, imports map[string]string, trustOwn bool) bool {
	nothingNew := true
	complete := walkToolFiles(root, tool, projectfs.Access{}, func(rel string, data func() ([]byte, error)) bool {
		synced, isOutput := outputs[rel]
		found, isImported := imports[rel]
		if !isOutput && !isImported {
			nothingNew = trustOwn
			return nothingNew
		}
		content, err := data()
		if err != nil {
			nothingNew = false
			return false
		}
		nothingNew = isOutput && adapters.MatchesSum(content, synced) || isImported && adapters.ContentSum(string(content)) == found
		return nothingNew
	})
	return complete && nothingNew
}

// importedToolFilesOf sums the files of each of tools (see
// importedToolFiles), with nil for a tool whose files it cannot sum.
func importedToolFilesOf(root string, tools []string, access projectfs.Access) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, tool := range tools {
		files, ok := importedToolFiles(root, tool, access)
		if !ok {
			files = nil
		}
		out[tool] = files
	}
	return out
}

// importedToolFiles returns the sum of every file under the marker paths
// of tool, by its slash path from root, or false when the folders are
// too large to read whole or a file cannot be read.
func importedToolFiles(root, tool string, access projectfs.Access) (map[string]string, bool) {
	files := map[string]string{}
	ok := true
	complete := walkToolFiles(root, tool, access, func(rel string, data func() ([]byte, error)) bool {
		content, err := data()
		if err != nil {
			ok = false
			return false
		}
		files[rel] = adapters.ContentSum(string(content))
		return true
	})
	return files, complete && ok
}

// walkToolFiles calls visit with the slash path from root of each file
// under the input paths of tool (see toolInputPaths), and a reader of its bytes, until visit
// returns false. It reports false when it stopped early: visit said so,
// a folder could not be read, or it passed markerWalkLimit files. Like
// the importers, it reads only regular files inside the project, so a
// pipe, socket, device, or link leading out is never opened, and it
// leaves out the runtime trees an importer skips.
func walkToolFiles(root, tool string, access projectfs.Access, visit func(rel string, data func() ([]byte, error)) bool) bool {
	im := importer{files: access}
	seen := 0
	stopped := false
	cfg, _, _ := config.LoadWithAccess(root, access)
	for _, marker := range toolInputPaths(cfg, tool) {
		err := filepath.WalkDir(filepath.Join(root, marker), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if importRuntimeDir(tool, rel) || isPackagesDir(d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !projectfs.RegularFileInsideWithAccess(root, path, access) {
				return nil
			}
			if seen++; seen > markerWalkLimit {
				return fs.ErrExist
			}
			if !visit(rel, func() ([]byte, error) { return im.readRegular(path) }) {
				stopped = true
				return fs.SkipAll
			}
			return nil
		})
		if err != nil || stopped {
			return false
		}
	}
	return true
}

// importInputFiles names, for each importer that reads one, the files
// outside its marker paths it reads, such as Claude's project root
// .mcp.json, from the constants and settings the importer itself uses.
var importInputFiles = map[string]func(cfg *config.Config) []string{
	"claude":      func(*config.Config) []string { return []string{claudeMCPFile} },
	"aider":       aiderImportInputFiles,
	"amp":         ampImportInputFiles,
	"copilot":     func(*config.Config) []string { return []string{copilotMCPFile, copilotCLIMCPFile, copilotRootMCPFile} },
	"opencode":    func(*config.Config) []string { return opencodeProjectConfigFiles },
	"pi":          func(*config.Config) []string { return []string{piOverrideInstructions} },
	"openhands":   openhandsImportInputPaths,
	"antigravity": func(cfg *config.Config) []string { return []string{antigravityMCPFileFromCfg(cfg)} },
	"codebuddy":   func(*config.Config) []string { return []string{".mcp.json", "mcp.json"} },
}

// toolInputPaths returns the paths whose files the import of tool reads,
// as far as they are known: its marker paths, its entry point file, the
// files importInputFiles names, and each file path its outputs block
// configures. Paths under another one are left out, so no file is read
// twice.
func toolInputPaths(cfg *config.Config, tool string) []string {
	paths := slices.Clone(targetMarkers[tool])
	paths = append(paths, adapters.EntryPointPath(cfg, tool))
	if extra, ok := importInputFiles[tool]; ok {
		paths = append(paths, extra(cfg)...)
	}
	if cfg != nil {
		o := cfg.Outputs[tool]
		paths = append(paths, o.MCPFile, o.RootMCPFile, o.ConfFile, o.HooksFile)
	}
	var out []string
	for _, p := range paths {
		if p == "" || filepath.IsAbs(p) {
			continue
		}
		p = filepath.Clean(p)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return slices.DeleteFunc(out, func(p string) bool {
		return slices.ContainsFunc(out, func(other string) bool { return other != p && filealias.LexicallyUnder(p, other) })
	})
}

// importRuntimeDir reports whether rel, a slash path from the project
// root, is a folder a tool writes while it runs, which its importer
// skips (see claudeRuntimeDirs).
func importRuntimeDir(tool, rel string) bool {
	dir, name := path.Split(rel)
	return tool == "claude" && path.Clean(dir) == claudeDir && slices.Contains(claudeRuntimeDirs, name)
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

// refuseImportLinksFirst runs the link check import runs, before use
// changes the project, when the run imports one of targets, picked as
// useTools picks them. A run that imports nothing reads no tool file.
func (im importer) refuseImportLinksFirst(cfg *config.Config, targets, importing []string) error {
	if !slices.ContainsFunc(targets, func(t string) bool {
		return slices.Contains(importSourceNames, t) && (slices.Contains(importing, t) && im.hasOwnConfig(cfg, t) || im.uncapturedInstructions(cfg, t))
	}) {
		return nil
	}
	return im.checkImportNativeLinks(".", cfg)
}

func heldInstructionsWithSession(sess *adapters.Session, captured string) (string, error) {
	local, err := sess.ReadLocalInstructions()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(local) == "" {
		return captured, nil
	}
	return captured + "\n\n" + local, nil
}

func (im importer) uncapturedInstructions(cfg *config.Config, target string) bool {
	files := im.files
	path := adapters.EntryPointPath(cfg, target)
	if path == "" || cfg.IsUnmanaged(path) {
		return false
	}
	captured := ""
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.SetProjectFileAccess(files)
	if data, err := sess.ReadInstructionsFile(".", adapters.AgnosticEntryPointPath); err == nil {
		captured = header.Strip(string(data))
	}
	held, err := heldInstructionsWithSession(sess, captured)
	if err != nil {
		return false
	}
	// A preview copy holds a link into .git as a link to nothing, so the
	// project's file answers.
	if original, ok := files.PreviewOriginal(path); ok {
		path = original
	}
	uncaptured, err := im.handWrittenUncaptured(path, held)
	return err == nil && uncaptured
}

func (im importer) hasOwnConfig(cfg *config.Config, target string) bool {
	path := adapters.EntryPointPath(cfg, target)
	// The importer reads the instructions file even when unmanaged, so a
	// tool whose file stays its own is not imported at all.
	if path != "" && cfg.IsUnmanaged(path) {
		return false
	}
	if slices.Contains(detectExistingTargetsWithAccess(".", im.files), target) {
		return true
	}
	if path == "" {
		return false
	}
	data, err := im.readBounded(path)
	if _, big := errors.AsType[*projectfs.FileTooLargeError](err); big {
		return true
	}
	return err == nil && strings.TrimSpace(string(data)) != "" && !header.Has(string(data))
}

func (im importer) handWrittenUncaptured(path, captured string) (bool, error) {
	data, err := projectfs.ReadBounded(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if projectfs.NamesFile(err) {
		return false, projectfs.ReadError(path, err)
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if strings.TrimSpace(string(data)) == "" || header.Has(string(data)) {
		return false, nil
	}
	body := im.uncapturedEntryBody(".", path, captured, string(data))
	// A CLAUDE.md that pulls AGENTS.md in with @AGENTS.md adds only
	// what follows that line.
	if rest, ok := adapters.SplitAgentsCompanion(body); ok {
		body = rest
	}
	if strings.TrimSpace(body) == "" {
		return false, nil
	}
	_, missing, _ := markdown.FoldText(captured, captured, body)
	return len(missing) > 0, nil
}
