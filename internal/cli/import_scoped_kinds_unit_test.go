package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportKiroAgentDocument_MovesNameInPlace(t *testing.T) {
	in := "---\ndescription: Reviews # why\nname: Rev Bot\nmodel: auto\n---\n\nBody.\n"
	got, err := importKiroAgentDocument([]byte(in), "rev", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\ndescription: Reviews # why\nmodel: auto\nx-kiro:\n  name: Rev Bot\n---\n\nBody.\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Import says which scoped keys it keeps without seeing them: one the
// native file has no field for stays in the spec even when deleted there.
func TestImportScopedTargetKeys_NotesKeysTheNativeFileDoesNotCarry(t *testing.T) {
	root := testutil.TempCwd(t)
	dst := filepath.Join(root, ".agnostic-ai", "skills", "rev", "SKILL.md")
	writeFile(t, dst, "---\nname: rev\nx-amp:\n  metadata:\n    owner: me\n  icon: x\n---\n\nBody.\n")
	var logged strings.Builder
	prev := logOut
	logOut = &logged
	t.Cleanup(func() { logOut = prev })
	got, err := importScopedTargetKeysKeeping([]byte("---\nname: rev\n---\n\nBody.\n"), dst, "amp", nil, importCarrying([]string{"name", "icon"}), true)
	if err != nil {
		t.Fatal(err)
	}
	flushKeptNote(dst, got)
	if want := "---\nname: rev\nx-amp:\n  metadata:\n    owner: me\n---\n\nBody.\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if want := "note: .agnostic-ai/skills/rev/SKILL.md keeps x-amp.metadata, which the amp file does not carry, so import cannot see a change to it there; edit the spec to change or remove it\n"; logged.String() != want {
		t.Errorf("notes:\n%s\nwant:\n%s", logged.String(), want)
	}
}
