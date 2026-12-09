package emit

func InlineRulesFor(target string) bool {
	return declarationsFor(target).InlineRules
}

// InlinesRulesIntoEntryPoint reports whether target delivers rule bodies
// by inlining them into its entry-point file. The legacy rules-file
// layout takes precedence when the adapter owns that write.
func InlinesRulesIntoEntryPoint(target string) bool {
	return InlineRulesFor(target)
}
