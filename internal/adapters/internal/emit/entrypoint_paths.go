package emit

import (
	_ "embed"
	"strings"
)

//go:embed entry_point_paths.txt
var standaloneEntryPointPaths string

// DefaultEntryPointPathFor looks up a conventional path even without the registry.
var DefaultEntryPointPathFor = func(target string) string {
	for line := range strings.SplitSeq(standaloneEntryPointPaths, "\n") {
		if name, path, ok := strings.Cut(line, "\t"); ok && name == target {
			return path
		}
	}
	return ""
}
