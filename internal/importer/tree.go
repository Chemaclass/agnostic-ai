package importer

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// importTree names the directories below a project root that import
// walks leave out: the ones git ignores, the ones holding their own
// `.git` entry (a nested clone, submodule, or worktree), and every
// `node_modules`, whose packages are other projects. None holds the
// project's own configuration, and a walk into an agent worktree
// imports every spec a second time. The root itself is never left out.
type importTree struct {
	root    string          // absolute
	ignored map[string]bool // root-relative slash paths git ignores
	// nested lists the repositories a preview copy dropped the `.git`
	// entry of, so the copy leaves out what the project leaves out.
	nested map[string]bool
	// links lists the folders a preview copy holds in place of a folder
	// link. A walk of the project does not follow the link, so a walk of
	// the copy leaves the folder out. An importer still opens a path
	// through it by name.
	links  map[string]bool
	onWalk func()
}

// importTreeGitTimeout bounds the git call that lists ignored paths. It
// runs once per import, so it gets far more room than a sync status call.
const importTreeGitTimeout = 30 * time.Second

// loadImportTree asks git which paths under root it ignores. Outside a
// repository, or without git, nothing counts as ignored and only nested
// `.git` entries are left out.
func loadImportTree(root string) importTree {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	tree := importTree{root: abs, ignored: map[string]bool{}}
	out, ok := gitquery.RunWithin(abs, importTreeGitTimeout, nil, true,
		"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if !ok {
		return tree
	}
	for p := range strings.SplitSeq(out, "\x00") {
		p = strings.TrimSuffix(p, "/")
		if p != "" && p != "." {
			tree.ignored[p] = true
		}
	}
	return tree
}

func (im Importer) WithImportTree(root string) Importer {
	if im.tree == nil {
		tree := loadImportTree(root)
		im.tree = &tree
	}
	return im
}

func (im Importer) importTreeFor(root string) importTree {
	if tree := im.tree; tree != nil {
		if tree.onWalk != nil {
			tree.onWalk()
		}
		if abs, err := filepath.Abs(root); err == nil && abs == tree.root {
			return *tree
		}
	}
	return loadImportTree(root)
}

// skipsDir reports whether a walk should leave out the directory at rel,
// a root-relative slash path. A walk prunes top-down, so rel's parents
// are known to be kept.
func (t importTree) skipsDir(rel string) bool {
	if rel == "." || rel == "" {
		return false
	}
	return isPackagesDir(path.Base(rel)) || t.links[rel] || t.ignores(rel) || t.isRepo(rel)
}

// isPackagesDir reports whether a directory named name holds installed
// packages, which are other projects like nested repositories.
func isPackagesDir(name string) bool {
	return name == spec.PackagesDirName
}

// ignores reports whether git ignores rel or a directory above it. Git
// lists an ignored directory without its contents.
func (t importTree) ignores(rel string) bool {
	for p := rel; p != "." && p != "/" && p != ""; p = path.Dir(p) {
		if t.ignored[p] {
			return true
		}
	}
	return false
}

// isRepo reports whether the directory rel holds its own `.git` entry.
func (t importTree) isRepo(rel string) bool {
	if t.nested[rel] {
		return true
	}
	_, err := os.Lstat(filepath.Join(t.root, filepath.FromSlash(rel), ".git"))
	return err == nil
}

// onNativePath reports whether the directory rel is nativeDir, or a
// leading part of it, under any directory the walk kept: `.cursor` and
// `.cursor/skills` in `pkg/.cursor/skills`. A walk keeps these even when
// git ignores them, because sync writes there and a project that ignores
// its generated output still imports it.
func onNativePath(rel, nativeDir string) bool {
	parts := strings.Split(nativeDir, "/")
	for i := 1; i <= len(parts); i++ {
		lead := strings.Join(parts[:i], "/")
		if rel == lead || strings.HasSuffix(rel, "/"+lead) {
			return true
		}
	}
	return false
}
