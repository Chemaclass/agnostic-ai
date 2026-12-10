package hookrun

var codexRules = targetRules{
	name: "codex",
	payload: payloadRules{vocabulary: vocabulary{pre: "PreToolUse", post: "PostToolUse", prompt: "UserPromptSubmit", sources: []string{"startup", "resume", "clear", "compact", "fork"}},
		prepare: prepareCodexPayload,
		tools:   payloadToolRules{edit: codexEditPayload},
		rawFields: map[string]rawMatchField{
			"SessionStart":  {name: "source"},
			"SubagentStart": {name: "agent_type"},
			"SubagentStop":  {name: "agent_type"},
			"PreCompact":    {name: "trigger"},
			"PostCompact":   {name: "trigger"},
		},
		toolAliases: map[string][]string{"apply_patch": {"apply_patch", "Edit", "Write"}}},
	runtime: runtimeRules{eventTimeout: codexEventTimeout, argv: codexArgv},
	native:  nativeRules{keepsSiblingTimeout: true},
}
