package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An override of a shared key takes the edited native value, the shared
// value stays, a scoped key deleted from the native file goes, and a
// delete marker or a key Cursor never writes stays.
func TestImportScopedTargetKeys_SharedAndDeletedKeys(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "rev.md")
	writeFile(t, dst, "---\nname: rev\nmodel: shared\nx-cursor:\n  model: cm # cursor only\n  readonly: true\n  color: null\n  tools: [Read]\n---\n\nBody.\n")
	native := "---\nname: rev\nmodel: cm2\n---\n\nBody.\n"
	got, err := importScopedTargetKeys([]byte(native), dst, "cursor", "tools")
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nname: rev\nmodel: shared\nx-cursor:\n  model: cm2 # cursor only\n  color: null\n  tools: [Read]\n---\n\nBody.\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	plain := filepath.Join(t.TempDir(), "plain.md")
	writeFile(t, plain, "---\nname: rev\nmodel: shared\n---\n\nBody.\n")
	if got, _ := importScopedTargetKeys([]byte(native), plain, "cursor"); string(got) != native {
		t.Errorf("a file whose spec scopes nothing changed:\n%s", got)
	}
	got, err = importScopedTargetKeys([]byte("---\nname: rev\n---\n\nBody.\n"), dst, "cursor", "tools")
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\nname: rev\nx-cursor:\n  color: null\n  tools: [Read]\n---\n\nBody.\n"; string(got) != want {
		t.Errorf("deleting every written scoped key natively:\n%s\nwant:\n%s", got, want)
	}
}

func TestImportScopedTargetKeysKeeping_PreservesUnwrittenKeyWithIncomingBlock(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "reviewer.md")
	writeFile(t, dst, "---\nname: reviewer\nx-openhands:\n  tools: [terminal]\n  skills: [review]\n---\n\nReview.\n")
	native := []byte("---\nname: reviewer\nx-openhands:\n  skills: [review]\n---\n\nReview.\n")
	got, err := importScopedTargetKeysKeeping(native, dst, "openhands", nil, func(key string) bool { return key == "tools" }, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "terminal") {
		t.Errorf("unwritten scoped tools lost: %s", got)
	}
}

func TestImport_ShowsRelativePathForDotDotPrefixedDirectory(t *testing.T) {
	root := testutil.TempCwd(t)
	t.Cleanup(func() { importPendingKeptNote = "" })
	var scoped yaml.Node
	if err := yaml.Unmarshal([]byte("model: custom"), &scoped); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..data", "agent.md")
	file := filepath.Join(root, path)
	writeFile(t, file, "---\nname: agent\n---\n")
	noteUnseenScopedKeys(scoped.Content[0], &yaml.Node{}, &yaml.Node{}, file, "x-codex", nil, func(string) bool { return true })
	if want := "note: " + filepath.ToSlash(path) + " keeps x-codex.model"; !strings.HasPrefix(importPendingKeptNote, want) {
		t.Errorf("note = %q, want prefix %q", importPendingKeptNote, want)
	}
}
