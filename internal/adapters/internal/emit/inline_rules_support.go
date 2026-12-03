package emit

import _ "embed"

//go:embed inline_rules_support.txt
var standaloneInlineRules string

var InlineRulesFor = func(target string) bool {
	inlines, _ := standaloneAdapterFlag(standaloneInlineRules, target)
	return inlines
}

// InlinesRulesIntoEntryPoint reports whether target delivers rule bodies
// by inlining them into its entry-point file. The legacy rules-file
// layout takes precedence when the adapter owns that write.
func InlinesRulesIntoEntryPoint(target string) bool {
	return InlineRulesFor(target)
}
