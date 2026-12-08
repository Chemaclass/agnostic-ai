package spec

import (
	"fmt"
	"path/filepath"
	"strings"
)

// NamespacedCommandFile maps a portable colon-separated name to a Markdown path.
func NamespacedCommandFile(name string) (string, error) {
	for _, part := range strings.Split(name, ":") {
		if part == "" {
			return "", fmt.Errorf("command %q: empty namespace segment", name)
		}
		if err := ValidateName(KindCommand, part); err != nil {
			return "", fmt.Errorf("command %q: %w", name, err)
		}
	}
	return filepath.FromSlash(strings.ReplaceAll(name, ":", "/") + ".md"), nil
}
