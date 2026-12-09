package hookrun

import "time"

var codeBuddyRules = targetRules{
	name: "codebuddy",
	payload: payloadRules{vocabulary: vocabulary{pre: "PreToolUse", post: "PostToolUse", prompt: "UserPromptSubmit", sources: []string{"startup", "resume", "clear", "compact"}},
		prepare:   prepareClaudePayload,
		tools:     payloadToolRules{edit: claudeEditPayload},
		rawFields: map[string]rawMatchField{"SessionStart": {name: "source"}}},
	runtime: runtimeRules{timeout: 60 * time.Second, argv: codeBuddyArgv, decideHandler: decideCodeBuddy},
}
