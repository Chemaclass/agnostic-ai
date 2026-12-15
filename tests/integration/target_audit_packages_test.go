package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetAudit_BuiltinPackagesCoverEveryCLIDependency(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	script, err := os.ReadFile(filepath.Join(root, "scripts", "target-facts.sh"))
	if err != nil {
		t.Fatal(err)
	}
	_, shared, found := strings.Cut(strings.ReplaceAll(string(script), "\r\n", "\n"), "\nBUILTIN_SHARED_PATHS=\"")
	if !found {
		t.Fatal("scripts/target-facts.sh has no BUILTIN_SHARED_PATHS")
	}
	shared, _, _ = strings.Cut(shared, "\"")
	var sharedFolders []string
	for line := range strings.SplitSeq(shared, "\n") {
		if strings.HasPrefix(line, "internal/") && strings.HasSuffix(line, "/") {
			sharedFolders = append(sharedFolders, line)
		}
	}
	list, err := os.ReadFile(filepath.Join(root, "scripts", "audit-manifest", "builtin-packages.txt"))
	if err != nil {
		t.Fatal(err)
	}
	review := map[string]bool{}
	skip := map[string]bool{}
	for line := range strings.SplitSeq(strings.ReplaceAll(string(list), "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		verdict, rest, _ := strings.Cut(line, " ")
		folder, reason, _ := strings.Cut(rest, " ")
		switch {
		case !strings.HasPrefix(folder, "internal/"):
			t.Errorf("builtin-packages.txt: %q names no internal/ package folder", line)
		case review[folder] || skip[folder]:
			t.Errorf("builtin-packages.txt lists %s twice", folder)
		case verdict == "review" && reason == "":
			review[folder] = true
		case verdict == "skip" && strings.TrimSpace(reason) != "":
			skip[folder] = true
		default:
			t.Errorf("builtin-packages.txt: %q is neither `review <folder>` nor `skip <folder> <reason>`", line)
		}
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(folder))); err != nil || !info.IsDir() || !holdsGoFile(t, filepath.Join(root, filepath.FromSlash(folder))) {
			t.Errorf("builtin-packages.txt lists %s, which is no Go package folder: delete its line", folder)
		}
	}
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if and .Module .Module.Main}}{{.Module.Path}} {{.ImportPath}}{{end}}", "./internal/cli")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps ./internal/cli: %v", err)
	}
	used := map[string]bool{}
	for line := range strings.SplitSeq(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		module, path, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		pkg := strings.TrimPrefix(path, module+"/")
		if !strings.HasPrefix(pkg, "internal/") {
			continue
		}
		var owners []string
		for _, folder := range sharedFolders {
			if strings.HasPrefix(pkg+"/", folder) {
				owners = append(owners, "BUILTIN_SHARED_PATHS "+folder)
			}
		}
		if len(owners) == 0 && (pkg == "internal/adapters" || strings.HasPrefix(pkg, "internal/adapters/")) {
			owners = append(owners, "adapter ownership")
		}
		for folder := range review {
			if pkg == folder || strings.HasPrefix(pkg, folder+"/") {
				owners = append(owners, "review "+folder)
				used[folder] = true
			}
		}
		if skip[pkg] {
			owners = append(owners, "skip "+pkg)
			used[pkg] = true
		}
		switch len(owners) {
		case 0:
			t.Errorf("internal/cli depends on %s, which scripts/audit-manifest/builtin-packages.txt does not list: add `review %s`, or `skip %s <reason>` when its code cannot alter built-in output", pkg, pkg, pkg)
		case 1:
		default:
			t.Errorf("%s is covered more than once (%s); keep one", pkg, strings.Join(owners, ", "))
		}
	}
	for _, listed := range []map[string]bool{review, skip} {
		for folder := range listed {
			if !used[folder] {
				t.Errorf("builtin-packages.txt lists %s, but internal/cli depends on no package at or under it: delete its line", folder)
			}
		}
	}
}
