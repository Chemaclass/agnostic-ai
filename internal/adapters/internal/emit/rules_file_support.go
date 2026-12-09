package emit

func RulesFileSupportFor(target string) (writes, builtin bool) {
	declaration := declarationsFor(target)
	return declaration.WritesRulesFile, declaration.Builtin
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
