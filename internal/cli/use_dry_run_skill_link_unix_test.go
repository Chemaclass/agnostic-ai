//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Where the swap to a link fails at the folder's own path, the sync keeps
// the tool's own copy and writes its files; the plan lists those files and
// no link, as the real run writes them (#4734).
func TestUseDryRun_PlansTheFilesOfASkillFolderTheSyncCannotLink(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through any mode")
	}
	for name, block := range map[string]func(t *testing.T, dir string){
		"a file at the temporary link name": func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, ".cursor", "skills", "rev.agnostic-link"), "user file\n")
		},
		"a read-only skills folder": func(t *testing.T, dir string) {
			t.Helper()
			skills := filepath.Join(dir, ".cursor", "skills")
			if err := os.MkdirAll(skills, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "rev", "scripts", "run.sh"), "new\n")
			writeFile(t, filepath.Join(skills, "rev", "scripts", "run.sh"), "old\n")
			if err := os.Chmod(skills, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(skills, 0o755) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := sharedSkillsProject(t, true)
			testutil.SymlinkOrSkip(t, dir, filepath.Join(t.TempDir(), "probe"))
			block(t, dir)

			out, err := useOutput(t, "use", "--dry-run", "cursor")
			if err != nil {
				t.Fatalf("use --dry-run: %v\n%s", err, out)
			}
			if real, err := useOutput(t, "use", "cursor"); err != nil {
				t.Fatalf("use: %v\n%s", err, real)
			}
			folder := filepath.Join(".cursor", "skills", "rev")
			if info, err := os.Lstat(filepath.Join(dir, folder)); err != nil || !info.IsDir() {
				t.Fatalf("the real run left %s as %v, %v; want a folder", folder, info, err)
			}
			if strings.Contains(out, "would link "+folder+" ") {
				t.Errorf("the plan links a folder the real run keeps:\n%s", out)
			}
			if !strings.Contains(out, "would create "+filepath.Join(folder, "SKILL.md")+"\n") {
				t.Errorf("the plan misses the file the real run writes in %s:\n%s", folder, out)
			}
		})
	}
}
