package hookrun

var claudeRules = targetRules{
	name: "claude",
	payload: payloadRules{vocabulary: vocabulary{pre: "PreToolUse", post: "PostToolUse", prompt: "UserPromptSubmit", sources: []string{"startup", "resume", "clear", "compact"}, subagent: "SubagentStart"},
		prepare: prepareClaudePayload,
		tools:   payloadToolRules{edit: claudeEditPayload},
		rawFields: map[string]rawMatchField{
			"SessionStart":  {name: "source"},
			"SubagentStart": {name: "agent_type"},
		}},
	runtime: runtimeRules{eventTimeout: claudeEventTimeout, gitBashOnWindows: true, decideHandler: decideClaude},
	native:  nativeRules{checksOnFailure: true},
}
