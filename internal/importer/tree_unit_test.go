package importer

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestImportTree_ParallelWalksKeepTheirOwnIgnoreDecisions(t *testing.T) {
	checkRoot := func(kept, ignored string) {
		t.Run(kept, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			const nativeDir = ".cursor/skills"
			for _, scope := range []string{kept, ignored} {
				if err := os.MkdirAll(filepath.Join(root, scope, nativeDir), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			im := Importer{tree: &importTree{root: root, ignored: map[string]bool{ignored: true}}}
			tree := im.importTreeFor(root)
			if tree.root != root || !tree.skipsDir(ignored) || tree.skipsDir(kept) {
				t.Errorf("tree for %s: root %s, skips %s = %v, skips %s = %v", root, tree.root, ignored, tree.skipsDir(ignored), kept, tree.skipsDir(kept))
			}
			dirs, err := im.FindScopedSkillDirs(root, nativeDir)
			if err != nil {
				t.Fatal(err)
			}
			want := []scopedSkillDir{{Path: filepath.Join(root, kept, nativeDir), scope: kept}}
			if !slices.Equal(dirs, want) {
				t.Errorf("scoped skill directories = %v, want %v", dirs, want)
			}
		})
	}
	checkRoot("app", "docs")
	checkRoot("docs", "app")
}
