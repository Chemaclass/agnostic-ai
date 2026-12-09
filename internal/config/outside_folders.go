package config

import (
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// validateOutsideFolders rejects OutsideFoldersKey in the shared config,
// which a cloned repository writes. In agnostic-ai.local.yaml the list
// loads and counts for nothing, so its entries are not checked; LINT072
// says to move them.
func validateOutsideFolders(base map[string]any, basePath string) error {
	if sync, ok := base["sync"].(map[string]any); ok {
		if _, set := sync["allow-outside-folders"]; set {
			return errs.Coded(errs.CodeConfigDecode, "%s: %s is personal, since a cloned repository could list your own folders in it; move it to agnostic-ai.yaml in the user-level folder ($AGNOSTIC_AI_HOME, or ~/.agnostic-ai)", basePath, projectfs.OutsideFoldersKey)
		}
	}
	return nil
}
