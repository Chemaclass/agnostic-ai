package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// ignoreFileByTarget maps an import source to the ignore file its
// adapter emits. These are the targets with a documented
// ignore-file convention; every other target reports ignore specs as
// unsupported and has nothing to read back.
var ignoreFileByTarget = map[string]string{
	"aider":    ".aiderignore",
	"augment":  ".augmentignore",
	"crush":    ".crushignore",
	"cursor":   ".cursorignore",
	"gemini":   ".geminiignore",
	"qwen":     ".qwenignore",
	"junie":    ".aiignore",
	"kiro":     ".kiroignore",
	"kilo":     ".kilocodeignore",
	"trae":     ".trae/.ignore",
	"windsurf": ".devinignore",
}

// fallbackIgnoreFiles are further files a target emits from the same
// Ignore spec, read only when the primary file above is absent. Devin
// reads `.devinignore` and the legacy `.windsurfignore`, and sync
// writes both, so a project that hand-authored
// only the second one still has its patterns read back before sync
// takes the file over (#863).
var fallbackIgnoreFiles = map[string][]string{
	"windsurf": {".windsurfignore"},
}

// importIgnoreFile reads the target's hand-authored ignore file and
// writes its patterns into a fenced block in `<src.Ignore>/<target>.md`,
// where Markdown formatters leave them alone (#1275), so a project
// that kept credentials out of agent context by hand keeps doing so
// once agnostic-ai owns the file. Without this there was no read-back
// path at all and the emit side had nothing to point users at (#754).
//
// A file carrying the agnostic-ai provenance header imports nothing:
// the specs that produced it are already the source of truth, and
// reading it back would emit every pattern twice on the next sync.
// A missing or empty file imports nothing either. A target emitting a
// second file from the same spec falls back to it, first match wins.
//
// The imported spec targets the tool it came from: an ignore file
// describes that tool's indexing, and an unscoped spec made every sync
// report it as unsupported by the other configured targets (#1274).
func (im Importer) importIgnoreFile(root, target string, src config.Sources) (int, error) {
	name, ok := ignoreFileByTarget[target]
	if !ok {
		return 0, nil
	}
	return im.importIgnoreFiles(root, target, src, append([]string{name}, fallbackIgnoreFiles[target]...))
}

func (im Importer) importIgnoreFiles(root, target string, src config.Sources, candidates []string) (int, error) {
	if src.Ignore == "" {
		return 0, nil
	}
	var (
		name string
		data []byte
		err  error
	)
	for _, candidate := range candidates {
		path := config.ResolveSourcePath(root, filepath.FromSlash(candidate))
		data, err = im.readRegular(path)
		if err == nil {
			name = candidate
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return 0, fmt.Errorf("read %s: %w", path, err)
		}
	}
	if err != nil {
		return 0, nil
	}
	if header.Has(string(data)) {
		return 0, nil
	}
	// A BOM must not move behind the generated header and into a pattern.
	body := strings.TrimPrefix(string(data), "\uFEFF")
	body = strings.Trim(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if strings.Trim(body, " \n") == "" {
		return 0, nil
	}
	if err := im.ImportMkdirAll(im.importSourcePath(root, src.Ignore)); err != nil {
		return 0, fmt.Errorf("mkdir %s: %w", src.Ignore, err)
	}
	out := filepath.Join(im.importSourcePath(root, src.Ignore), target+".md")
	fence := ignoreSpecFence(body)
	specFile, err := writeFrontmatter(map[string]any{
		"name":        target,
		"description": "Imported from " + name + ".",
		"target":      target,
	}, fence+"gitignore\n"+body+"\n"+fence)
	if err != nil {
		return 0, fmt.Errorf("render %s: %w", out, err)
	}
	if err := im.ImportWriteFile(out, specFile, 0o644); err != nil {
		return 0, fmt.Errorf("write %s: %w", out, err)
	}
	return 1, nil
}

// ignoreSpecFence returns a backtick fence longer than any backtick run
// that starts a pattern line, so no pattern can close the block early.
func ignoreSpecFence(patterns string) string {
	longest := 2
	for _, line := range strings.Split(patterns, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if n := len(trimmed) - len(strings.TrimLeft(trimmed, "`")); n > longest {
			longest = n
		}
	}
	return strings.Repeat("`", longest+1)
}
