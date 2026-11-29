package cli

import (
	"path/filepath"
	"testing"
)

func TestHookGuard_AfterEditReadsARelativePathFromTheStartFolder(t *testing.T) {
	guardProject(t)
	hooks := filepath.Join(".agnostic-ai", "hooks")
	writeFile(t, filepath.Join(hooks, "bad.yaml"), "event: PreToolUse\nrun: echo hi\n")
	t.Chdir(hooks)

	_, err := runHookGuard(t, `{"tool_name":"Write","tool_input":{"file_path":"bad.yaml"}}`, "after-edit", "-t", "claude")

	wantGuardReport(t, err, "LINT052")
}

// Augment names paths from the workspace root, wherever the hook starts.
func TestHookGuard_AfterEditStillReadsARootRelativePathFromASubfolder(t *testing.T) {
	guardProject(t)
	hooks := filepath.Join(".agnostic-ai", "hooks")
	writeFile(t, filepath.Join(hooks, "bad.yaml"), "event: PreToolUse\nrun: echo hi\n")
	t.Chdir(hooks)

	for _, target := range []string{"augment", "claude"} {
		payload := `{"tool_name":"Write","tool_input":{"file_path":".agnostic-ai/hooks/bad.yaml","path":".agnostic-ai/hooks/bad.yaml"}}`
		if target == "augment" {
			payload = `{"tool_name":"write","tool_input":{"path":".agnostic-ai/hooks/bad.yaml"}}`
		}
		_, err := runHookGuard(t, payload, "after-edit", "-t", target)
		wantGuardReport(t, err, "LINT052")
	}
}

// A path that names an existing file from the project root is that
// file, as on main. A spec of the same name in the start folder was not
// edited, so its lint errors are not reported.
func TestHookGuard_AfterEditPrefersTheRootRelativeFileThatExists(t *testing.T) {
	guardProject(t)
	hooks := filepath.Join(".agnostic-ai", "hooks")
	writeFile(t, "build.yaml", "name: build\n")
	writeFile(t, filepath.Join(hooks, "build.yaml"), "event: PreToolUse\nrun: echo hi\n")
	t.Chdir(hooks)

	out, err := runHookGuard(t, `{"tool_name":"Write","tool_input":{"file_path":"build.yaml"}}`, "after-edit", "-t", "claude")
	if err != nil || out != "" {
		t.Errorf("want no output and exit 0, got %v %q", err, out)
	}
}

// One patch is read from one folder. A root file that shares a name
// with one of the patched specs must not pull that path to the root
// when the other path exists only in the start folder.
func TestHookGuard_AfterEditReadsAWholePatchFromOneFolder(t *testing.T) {
	guardProject(t)
	hooks := filepath.Join(".agnostic-ai", "hooks")
	writeFile(t, "build.yaml", "name: build\n")
	writeFile(t, filepath.Join(hooks, "audit.yaml"), "event: Stop\ncommand: 'true'\n")
	writeFile(t, filepath.Join(hooks, "build.yaml"), "event: PreToolUse\nrun: echo hi\n")
	t.Chdir(hooks)
	patch := "*** Begin Patch\n*** Update File: audit.yaml\n@@\n-a\n+b\n*** Update File: build.yaml\n@@\n-a\n+b\n*** End Patch\n"

	_, err := runHookGuard(t, `{"tool_name":"apply_patch","tool_input":{"command":`+jsonString(patch)+`}}`, "after-edit", "-t", "codex")

	wantGuardReport(t, err, "LINT052 [error] "+filepath.Join(hooks, "build.yaml"))
}
