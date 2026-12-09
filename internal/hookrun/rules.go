package hookrun

type targetRules struct {
	name    string
	payload payloadRules
	runtime runtimeRules
	native  nativeRules
}

var orderedTargetRules = [...]*targetRules{
	&codeBuddyRules,
	&claudeRules,
	&codexRules,
	&geminiRules,
	&traeRules,
	&openHandsRules,
	&gooseRules,
	&augmentRules,
	&cursorRules,
	&crushRules,
	&copilotRules,
	&factoryRules,
	&qoderRules,
	&antigravityRules,
	&kiroRules,
	&windsurfRules,
	&clineRules,
}

var targetRulesByName = func() map[string]*targetRules {
	rules := make(map[string]*targetRules, len(orderedTargetRules))
	for _, target := range orderedTargetRules {
		rules[target.name] = target
	}
	return rules
}()

var defaultTargetRules targetRules

func rulesFor(target string) *targetRules {
	if rules := targetRulesByName[target]; rules != nil {
		return rules
	}
	return &defaultTargetRules
}

func Targets() []string {
	names := make([]string, len(orderedTargetRules))
	for i, rules := range orderedTargetRules {
		names[i] = rules.name
	}
	return names
}

func Supported(target string) bool { return rulesFor(target).name != "" }
