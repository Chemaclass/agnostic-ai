//go:build !windows

package importer

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func createImportSourceAlias(target, alias string) error {
	rel, err := filepath.Rel(config.ResolveSourceExisting(filepath.Dir(alias)), target)
	if err != nil {
		return fmt.Errorf("resolve source preview alias %s: %w", alias, err)
	}
	if err := os.Symlink(rel, alias); err != nil {
		return fmt.Errorf("%s: %w", alias, err)
	}
	return nil
}

// symlinkNeedsRight reports whether err is Windows refusing a symlink to
// a user without the right to make one. Elsewhere it never is.
func symlinkNeedsRight(error) bool { return false }
