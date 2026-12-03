package emit

import (
	_ "embed"
	"strings"
)

// Standalone adapters can classify configured peers without loading the adapter registry.
//
//go:embed rules_file_support.txt
var standaloneRulesFileSupport string

var RulesFileSupportFor = standaloneRulesFileSupportFor

func standaloneRulesFileSupportFor(target string) (writes, builtin bool) {
	return standaloneAdapterFlag(standaloneRulesFileSupport, target)
}

func standaloneAdapterFlag(snapshot, target string) (value, builtin bool) {
	for line := range strings.SplitSeq(snapshot, "\n") {
		if name, flag, ok := strings.Cut(line, "\t"); ok && name == target {
			return flag == "true", true
		}
	}
	return false, false
}

// WritesRulesFile reports whether target's adapter writes
// outputs.<target>.rules-file.
func WritesRulesFile(target string) bool {
	writes, _ := RulesFileSupportFor(target)
	return writes
}

// IgnoresRulesFile reports whether target is a built-in whose adapter
// writes no outputs.<target>.rules-file, so sync ignores the key.
func IgnoresRulesFile(target string) bool {
	writes, builtin := RulesFileSupportFor(target)
	return builtin && !writes
}
