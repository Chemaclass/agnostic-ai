package cli

import (
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

func (g userTarget) overrideRoot(home string, getenv func(string) string) string {
	if g.fixedRoot != "" {
		return g.fixedRoot
	}
	root := getenv(g.rootEnv)
	if g.rootEnv != "KIRO_HOME" {
		return root
	}
	if !filepath.IsAbs(root) {
		return ""
	}
	root = filepath.Clean(root)
	if _, inside := filealias.PathBelow(root, home); filepath.Dir(root) == root || inside {
		return ""
	}
	return root
}
