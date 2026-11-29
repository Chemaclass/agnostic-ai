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
