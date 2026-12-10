package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const workingDirectoryDecision = "decision 036 in docs/internal/decisions.md"

func TestWorkingDirectory_OnlyPinnedFilesChangeIt(t *testing.T) {
	pinned := map[string]int{
		"internal/cli/hook_guard.go":            2,
		"internal/cli/hook_worktree_refresh.go": 2,
		"internal/cli/import_preview.go":        2,
		"internal/cli/project.go":               2,
		"internal/cli/sync_against.go":          5,
		"internal/cli/view.go":                  2,
		"internal/cli/view_installed.go":        2,
	}
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	found := map[string][]int{}
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(walked string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, walked)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(fset, walked, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			if lines := workingDirectoryChanges(fset, file); len(lines) > 0 {
				found[filepath.ToSlash(rel)] = lines
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(found)) {
		if lines := found[file]; len(lines) > pinned[file] {
			t.Errorf("%s changes the working directory at lines %v, %d pinned; only the pinned files may, see %s", file, lines, pinned[file], workingDirectoryDecision)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(pinned)) {
		if got := len(found[file]); got < pinned[file] {
			t.Errorf("%s has %d working directory changes, %d pinned: lower its count in this test, or drop it at zero (%s)", file, got, pinned[file], workingDirectoryDecision)
		}
	}
}

func TestWorkingDirectory_ScannerMatchesTheImportNotTheText(t *testing.T) {
	source := `package sample

import (
	sys "syscall"
	files "os"
	. "os"
	"golang.org/x/sys/unix"
	win "golang.org/x/sys/windows"
)

type holder struct{ os struct{ Chdir func(string) error } }

func probe(h holder) {
	// os.Chdir("comment")
	_ = "os.Chdir(\"string\")"
	_ = files.Chdir("aliased")
	_ = sys.Chdir("syscall")
	_ = Chdir("dot import")
	change := files.Chdir
	_ = change
	_ = h.os.Chdir("field")
	_ = files.Getwd
	_ = files.Chdir("nested").Error()
	_ = sys.Fchdir(0)
	_ = sys.SetCurrentDirectory(nil)
	_ = unix.Chdir("unix")
	_ = unix.Fchdir(0)
	_ = win.SetCurrentDirectory(nil)
	_ = files.Fchdir
	_ = unix.Getwd
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := workingDirectoryChanges(fset, file), []int{6, 16, 17, 19, 23, 24, 25, 26, 27, 28}; !slices.Equal(got, want) {
		t.Errorf("lines = %v, want %v", got, want)
	}
}

func workingDirectoryChanges(fset *token.FileSet, file *ast.File) []int {
	changers := map[string][]string{
		"os":                       {"Chdir"},
		"syscall":                  {"Chdir", "Fchdir", "SetCurrentDirectory"},
		"golang.org/x/sys/unix":    {"Chdir", "Fchdir"},
		"golang.org/x/sys/windows": {"SetCurrentDirectory"},
	}
	packages := map[string][]string{}
	var lines []int
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || changers[importPath] == nil {
			continue
		}
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		switch name {
		case "_":
		case ".":
			// A dot import hides the package at the call, so the import itself counts.
			lines = append(lines, fset.Position(spec.Pos()).Line)
		default:
			packages[name] = changers[importPath]
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := selector.X.(*ast.Ident); ok && slices.Contains(packages[pkg.Name], selector.Sel.Name) {
			lines = append(lines, fset.Position(selector.Pos()).Line)
		}
		return true
	})
	return lines
}
