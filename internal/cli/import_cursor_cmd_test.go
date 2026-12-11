package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportCmd_CursorRoutes(t *testing.T) {
	dir := t.TempDir()
	writeMinimalConfig(t, dir, ".agnostic-ai")
	mdc := `---
description: routed
---

body
`
	writeFile(t, filepath.Join(dir, ".cursor", "rules", "routed.mdc"), mdc)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "cursor"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "rules", "routed.md")); err != nil {
		t.Error("expected .agnostic-ai/rules/routed.md after import cursor")
	}
}
