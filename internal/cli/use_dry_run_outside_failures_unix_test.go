//go:build unix

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A write the preview skips outside the project fails in the dry run as it
// fails in the real run, with the same error, and the dry run still
// changes nothing outside its copy (#4752).
func TestUseDryRun_EndsAsTheRealRunOnAWriteOutsideTheProjectItCannotMake(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through any mode")
	}
	cases := []struct {
		name string
		// lock lays out the paths the run cannot write and returns
		// those to make read-only.
		lock func(t *testing.T, project, home string) []string
	}{
		{name: "info/exclude read-only", lock: func(t *testing.T, project, _ string) []string {
			t.Helper()
			path := filepath.Join(project, ".git", "info", "exclude")
			writeFile(t, path, "# git ls-files --others --exclude-from=.git/info/exclude\n")
			return []string{path}
		}},
		{name: ".git/info read-only", lock: func(t *testing.T, project, _ string) []string {
			t.Helper()
			path := filepath.Join(project, ".git", "info")
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			return []string{path}
		}},
		{name: "memory home read-only", lock: func(t *testing.T, _, home string) []string {
			t.Helper()
			return []string{home}
		}},
		{name: "memory home's local folder read-only", lock: func(t *testing.T, _, home string) []string {
			t.Helper()
			path := filepath.Join(home, "local")
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			return []string{path}
		}},
		{name: "memory home and info/exclude read-only", lock: func(t *testing.T, project, home string) []string {
			t.Helper()
			path := filepath.Join(project, ".git", "info", "exclude")
			writeFile(t, path, "# keep\n")
			return []string{home, path}
		}},
		{name: "a file where the memory home's local folder goes", lock: func(t *testing.T, _, home string) []string {
			t.Helper()
			writeFile(t, filepath.Join(home, "local"), "not a folder\n")
			return nil
		}},
	}
	tmp := regexp.MustCompile(`\.[0-9]+\.tmp`)
	// Each copy of the project gets its own store, named by its path.
	store := regexp.MustCompile(`/local/memory/[0-9]+-[0-9a-f]+`)
	// Targets emit at once, so the one that names the failure varies.
	target := regexp.MustCompile(`^[a-z-]+: `)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var errs [2]string
			var outs [2]string
			for i, args := range [][]string{{"use", "--dry-run", "claude"}, {"use", "claude"}} {
				isolateGit(t)
				repoMemoryProject(t, true)
				t.Setenv("HOME", t.TempDir())
				project, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				home := os.Getenv("AGNOSTIC_AI_HOME")
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: [memory]\ngitignore:\n  enabled: true\n")
				writeStore(t, filepath.Join(".agnostic-ai", "local", "memory"), map[string]string{"tabs.md": tabsFact})
				for _, locked := range tc.lock(t, project, home) {
					info, err := os.Stat(locked)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Chmod(locked, info.Mode().Perm()&^0o222); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(locked, info.Mode().Perm()) })
				}
				roots := []string{filepath.Join(project, ".git"), home}
				before := treeListing(t, roots...)
				var runErr error
				outs[i], runErr = useOutput(t, args...)
				if runErr != nil {
					if note, ok := errors.AsType[*useRollbackNote](runErr); ok {
						runErr = note.err
					}
					text := strings.NewReplacer(project, "<project>", home, "<home>").Replace(runErr.Error())
					text = target.ReplaceAllString(tmp.ReplaceAllString(text, ".N.tmp"), "<target>: ")
					errs[i] = store.ReplaceAllString(text, "/local/memory/<store>")
				}
				if i == 0 {
					if after := treeListing(t, roots...); !slices.Equal(after, before) {
						t.Errorf("the dry run changed files outside its copy:\n%s", listingDiff(before, after))
					}
				}
			}
			if errs[1] == "" {
				t.Fatalf("the real run wrote despite the lock:\n%s", outs[1])
			}
			if errs[0] != errs[1] {
				t.Errorf("the dry run ends with %q, the real run with %q\n%s", errs[0], errs[1], outs[0])
			}
		})
	}
}
