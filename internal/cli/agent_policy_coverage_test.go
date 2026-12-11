package cli

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Every target that takes agents either writes an agent's `hooks` and
// `permissionMode` or says they have no effect, never neither (#3052).
// Only a target that copies frontmatter verbatim writes a field and notes
// it.
func TestSync_AgentHooksAndPermissionModeAreWrittenOrNoted(t *testing.T) {
	verbatim := map[string]bool{"junie/hooks": true}
	fields := []struct{ field, frontmatter, written string }{
		{"hooks", "hooks:\n  PreToolUse:\n    - matcher: Bash\n      hooks:\n        - type: command\n          command: echo guard-3052\n", "guard-3052"},
		{"permissionMode", "permissionMode: plan\n", "permissionMode"},
	}
	for _, target := range adapters.Names() {
		a, _ := adapters.Get(target)
		if !slices.Contains(a.Capabilities(), spec.KindAgent) {
			continue
		}
		for _, f := range fields {
			t.Run(target+"/"+f.field, func(t *testing.T) {
				dir := testutil.TempCwd(t)
				silence(t)
				notes := new(bytes.Buffer)
				writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
				writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "guard.md"), "---\nname: guard\ndescription: Guards the shell.\n"+f.frontmatter+"---\n\nGuard.\n")
				mustSyncWithStderr(t, notes)

				field := f.written
				if target == "qwen" && f.field == "permissionMode" {
					field = "approvalMode: plan"
				}
				written := outputContains(t, dir, field)
				noted := strings.Contains(notes.String(), "`"+f.field+"` on 1 agent has no effect on "+target+" (")
				if wantNote := !written || verbatim[target+"/"+f.field]; noted != wantNote {
					t.Errorf("%s: written=%v noted=%v; notes:\n%s", f.field, written, noted, notes)
				}
			})
		}
	}
}

func outputContains(t *testing.T, root, needle string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".agnostic-ai" || d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), needle) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// sync --scope user writes agents without the project coverage report, so
// Qwen's permissionMode note must come from its own agent writer.
func TestSyncUser_NotesQwenAgentPermissionMode(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agents", "guard.md"), "---\nname: guard\ndescription: Guards the shell.\npermissionMode: acceptEdits\n---\n\nGuard.\n")
	writeFile(t, filepath.Join(source, "agents", "watch.md"), "---\nname: watch\ndescription: Watches the shell.\npermissionMode: acceptEdits\n---\n\nWatch.\n")
	_, errOut, err := runUserAgentTest("--only", "qwen")
	if err != nil {
		t.Fatalf("sync --scope user: %v", err)
	}
	if want := "`permissionMode` on 2 agents has no effect on qwen"; !strings.Contains(errOut, want) {
		t.Errorf("missing %q in:\n%s", want, errOut)
	}
}
