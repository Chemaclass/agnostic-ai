package approvals

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

const ModeEdits = "edits"

func (g *gate) projectEdit(r Request) bool {
	if g.policy.Resolve == nil || !filepath.IsAbs(r.Cwd) || r.Cwd != g.cwd || RouteFor(g.policy.Target).Mechanism(ModeEdits, runtime.GOOS) == nil {
		return false
	}
	for _, root := range g.roots {
		if filepath.Dir(root) == root || slices.Contains(g.homes(), root) {
			return false
		}
	}
	if info, err := os.Stat(g.cwd); err != nil || !info.IsDir() {
		return false
	}
	switch g.policy.Target {
	case "claude":
		path, _ := r.Input["file_path"].(string)
		switch r.Call {
		case "Write":
			_, ok := r.Input["content"].(string)
			return ok && len(r.Input) == 2 && g.editableFile(path)
		case "Edit":
			_, oldOK := r.Input["old_string"].(string)
			_, newOK := r.Input["new_string"].(string)
			if all, present := r.Input["replace_all"]; present {
				if _, ok := all.(bool); !ok {
					return false
				}
			}
			return oldOK && newOK && onlyKeys(r.Input, []string{"file_path", "old_string", "new_string", "replace_all"}) && g.editableFile(path)
		}
	case "codex":
		return r.Call == "apply_patch" && len(r.Input) == 1 && g.editablePatch(patchBody(r.Input))
	}
	return false
}

// The shared patch reader intentionally skips malformed headers and wrappers.
// Only a complete, unwrapped series of adds and updates can grant permission.
func (g *gate) editablePatch(body string) bool {
	body = strings.TrimSuffix(body, "\n")
	body, begin := strings.CutPrefix(body, "*** Begin Patch\n")
	body, end := strings.CutSuffix(body, "\n*** End Patch")
	if !begin || !end || strings.ContainsAny(body, "\x00\r") {
		return false
	}
	var file, update, changed, eof bool
	for line := range strings.SplitSeq(body, "\n") {
		path, edit := strings.CutPrefix(line, "*** Update File: ")
		if !edit {
			path = strings.TrimPrefix(line, "*** Add File: ")
		}
		switch {
		case path != line:
			if file && !changed || !g.editableFile(path) {
				return false
			}
			file, update, changed, eof = true, edit, false, false
		case !file || eof:
			return false
		case strings.HasPrefix(line, "+"), update && strings.HasPrefix(line, "-"):
			changed = true
		case update && (line == "@@" || strings.HasPrefix(line, "@@ ")):
			changed = false
		case update && strings.HasPrefix(line, " "):
		case update && changed && line == "*** End of File":
			eof = true
		default:
			return false
		}
	}
	return changed
}

func (g *gate) editableFile(name string) bool {
	if strings.HasPrefix(name, "~") || strings.ContainsAny(name, "\\:") || strings.TrimSpace(name) != name ||
		strings.ContainsFunc(name, unicode.IsControl) || slices.Contains(strings.Split(name, "/"), "..") {
		return false
	}
	abs, ok := g.path(name, g.cwd)
	if !ok || sensitiveEditPath(abs) {
		return false
	}
	resolved := filepath.Clean(g.policy.Resolve(abs))
	if !g.within(resolved) || sensitiveEditPath(resolved) {
		return false
	}
	root := g.roots[0]
	rel, inside := filealias.PathBelow(root, abs)
	if !inside || rel == "." {
		return false
	}
	// A symlink can point at a protected path. A hard link can also alias
	// an unrelated file outside the checkout.
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false
		}
		if root == abs {
			return info.Mode().IsRegular() && singleLink(info)
		}
		if !info.IsDir() {
			return false
		}
	}
	return true
}

func sensitiveEditPath(path string) bool {
	for part := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		lower := strings.ToLower(part)
		switch lower {
		case ".git", ".claude", ".codex", ".agnostic-ai", ".ssh", ".env",
			"agnostic-ai.yaml", "agnostic.config.yaml", "agnostic-ai.local.yaml":
			return true
		}
		if strings.HasPrefix(lower, ".env.") {
			return true
		}
	}
	return false
}
