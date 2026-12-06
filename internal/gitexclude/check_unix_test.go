//go:build unix

package gitexclude

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

func TestCheckUpdate_FailsAsUpdateDoesAndChangesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through any mode")
	}
	addLine := func(content string) string { return content + "/out\n" }
	tmp := regexp.MustCompile(`\.[0-9]+\.tmp`)
	for name, tc := range map[string]struct {
		layout func(t *testing.T, git string) (locked string)
	}{
		"a read-only exclude file": {func(t *testing.T, git string) string {
			t.Helper()
			writeTestFile(t, filepath.Join(git, "info", "exclude"), "# keep\n")
			return filepath.Join(git, "info", "exclude")
		}},
		"a read-only info folder without a lock": {func(t *testing.T, git string) string {
			t.Helper()
			writeTestFile(t, filepath.Join(git, "info", "exclude"), "# keep\n")
			return filepath.Join(git, "info")
		}},
		"a read-only git folder without info": {func(t *testing.T, git string) string {
			t.Helper()
			if err := os.MkdirAll(git, 0o755); err != nil {
				t.Fatal(err)
			}
			return git
		}},
	} {
		t.Run(name, func(t *testing.T) {
			git := filepath.Join(t.TempDir(), ".git")
			locked := tc.layout(t, git)
			info, err := os.Stat(locked)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(locked, info.Mode().Perm()&^0o222); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(locked, info.Mode().Perm()) })
			path := filepath.Join(git, "info", "exclude")

			before := listTree(t, git)
			checkErr := CheckUpdate(path, addLine)
			if after := listTree(t, git); !slices.Equal(after, before) {
				t.Errorf("CheckUpdate changed %v to %v", before, after)
			}
			updateErr := Update(path, addLine)
			if checkErr == nil || updateErr == nil {
				t.Fatalf("CheckUpdate: %v; Update: %v; want both to fail", checkErr, updateErr)
			}
			if got, want := tmp.ReplaceAllString(checkErr.Error(), ".N.tmp"), tmp.ReplaceAllString(updateErr.Error(), ".N.tmp"); got != want {
				t.Errorf("CheckUpdate: %q\nUpdate:      %q", got, want)
			}
		})
	}
}

func TestCheckUpdate_FollowsALockLinkAsTheCreateDoes(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through any mode")
	}
	addLine := func(content string) string { return content + "/out\n" }
	for name, target := range map[string]func(t *testing.T, base string) string{
		"into a missing folder": func(t *testing.T, base string) string {
			t.Helper()
			return filepath.Join(base, "missing", "lock")
		},
		"into a read-only folder": func(t *testing.T, base string) string {
			t.Helper()
			dir := filepath.Join(base, "ro")
			if err := os.Mkdir(dir, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			return filepath.Join(dir, "lock")
		},
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			path := filepath.Join(base, ".git", "info", "exclude")
			writeTestFile(t, path, "# keep\n")
			if err := os.Symlink(target(t, base), filepath.Join(filepath.Dir(path), "agnostic-ai-exclude.lock")); err != nil {
				t.Fatal(err)
			}

			checkErr := CheckUpdate(path, addLine)
			updateErr := Update(path, addLine)

			if checkErr == nil || updateErr == nil || checkErr.Error() != updateErr.Error() {
				t.Errorf("CheckUpdate: %v\nUpdate:      %v", checkErr, updateErr)
			}
		})
	}
}

func TestCheckUpdate_PassesAnEditThatChangesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through any mode")
	}
	path := filepath.Join(t.TempDir(), "info", "exclude")
	writeTestFile(t, path, "/out\n")
	writeTestFile(t, filepath.Join(filepath.Dir(path), "agnostic-ai-exclude.lock"), "")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := CheckUpdate(path, func(content string) string { return content }); err != nil {
		t.Fatalf("CheckUpdate: %v", err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data := ""
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil && !os.IsPermission(err) {
				return err
			}
			data = string(b)
		}
		entries = append(entries, p+" "+info.Mode().String()+" "+data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}
