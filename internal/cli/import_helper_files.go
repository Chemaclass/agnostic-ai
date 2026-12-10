package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// helperFile names one tool-native file that lives outside the
// per-kind spec dirs (agents, skills, rules, hooks, mcps, commands)
// but must survive a `import` → `sync` round-trip. Examples: Claude's
// `CLAUDE.md` (project memory), operator `README.md` files,
// `statusline.sh` invoked from `settings.json` statusLine.command.
//
// Each helper is captured at import to
// `.agnostic-ai/overlays/<tool>/<basename>` (file mode preserved so an
// executable script stays executable) and restored at sync to
// `.<tool>/<basename>`.
type helperFile struct {
	tool, basename string
}

// helperFilesByTool lists every helper file each importer captures.
// Keep the list small: the goal is to preserve functional files the
// agent actually reads or executes, not every stray doc that happens
// to live under `.<tool>/`.
var helperFilesByTool = map[string][]helperFile{
	"claude": {
		{tool: "claude", basename: "CLAUDE.md"},
		{tool: "claude", basename: "README.md"},
		{tool: "claude", basename: "statusline.sh"},
	},
	"codex": {
		{tool: "codex", basename: "README.md"},
	},
}

// helperOverlayPath returns the captured overlay path for a helper.
func helperOverlayPath(root, tool, basename string) string {
	return filepath.Join(root, agnosticOverlayDir, tool, basename)
}

// captureHelperFiles copies the tool-native helper files declared in
// helperFilesByTool into the overlay tree, preserving file mode. A no-op
// per file when the source is missing — most projects do not ship every
// helper. Returns the basenames that were actually captured so the
// import summary can surface them.
//
// Basenames listed in exclude are skipped. The claude importer uses this
// to avoid double-capturing `.claude/CLAUDE.md` as a claude-private
// overlay when it was promoted to the shared `AGNOSTIC_AI.md` body
// (project keeps its instructions nested, with no root CLAUDE.md).
func captureHelperFiles(root, tool string, exclude ...string) ([]string, error) {
	return captureHelperFilesWithAccess(root, tool, projectfs.Access{}, exclude...)
}

func captureHelperFilesWithAccess(root, tool string, files projectfs.Access, exclude ...string) ([]string, error) {
	im := importer{files: files}
	skip := make(map[string]bool, len(exclude))
	for _, name := range exclude {
		skip[name] = true
	}
	var captured []string
	for _, h := range helperFilesByTool[tool] {
		if skip[h.basename] {
			continue
		}
		src := filepath.Join(root, "."+h.tool, h.basename)
		info, err := os.Stat(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return captured, fmt.Errorf("stat %s: %w", src, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		body, err := readEntryFileWithAccess(root, src, files)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return captured, fmt.Errorf("read %s: %w", src, err)
		}
		dst := helperOverlayPath(root, h.tool, h.basename)
		if err := im.importMkdirAll(filepath.Dir(dst)); err != nil {
			return captured, fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
		}
		if err := im.importWriteFile(dst, body, info.Mode().Perm()); err != nil {
			return captured, fmt.Errorf("write %s: %w", dst, err)
		}
		captured = append(captured, h.basename)
	}
	return captured, nil
}
