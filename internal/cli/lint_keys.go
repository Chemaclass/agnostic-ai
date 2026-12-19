package cli

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// specKeys lists every frontmatter key agnostic-ai or an adapter reads on
// agents, skills, rules, hooks, MCP servers, commands, reviews, and ignore
// files. It only decides what counts as a typo (see keyTypo), so a key
// read by a single target belongs here too. The spec-format page's field
// tables are checked against it in tests.
var specKeys = slices.Concat(sharedSpecKeys, agentSkillSpecKeys, ruleSpecKeys, hookSpecKeys, mcpSpecKeys)

// The keys by the kind of spec that reads them. A near miss is matched
// against the groups its own kind reads (see suggestKeys), so a rule's
// `id:` is not taken for the hook key `if:`.
var (
	sharedSpecKeys = []string{
		"name", "description", "scope", "target", "targets", "target-exclude", "targets-exclude",
	}
	agentSkillSpecKeys = []string{
		"tools", "allowed-tools", "model", "effort", "color", "readonly", "memory", "mcpServers", "permissionMode",
		"hooks", "disable-model-invocation", "argument-hint", "reasoningEffort", "temperature",
		"nickname_candidates", "permission", "agent", "subtask",
		"license", "workspaces",
	}
	ruleSpecKeys = []string{
		"globs", "paths", "alwaysApply",
	}
	hookSpecKeys = []string{
		"event", "matcher", "command", "args", "type", "timeout", "disabled", "async", "asyncRewake",
		"shell", "if", "commandWindows", "additionalContextLimit", "continueOnBlock", "failClosed",
		"loop_limit", "prompt", "server", "tool", "input", "statusMessage", "sequential",
	}
	mcpSpecKeys = []string{
		spec.MCPCommandCandidatesField,
		"agent-only", "url", "headers", "allowedEnvVars", "env", "cwd", "oauth", "roots", "auth", "trust", "version",
		"alwaysAllow", "alwaysLoad", "bareElicitationCapability", "discoveryCache", "api_key", "bearer_token_env_var", "connectionTimeout",
		"default_tools_approval_mode", "disabled_tools", "enabled_tools", "env_http_headers",
		"env_vars", "excludeTools", "includeTools", "http_headers_helper", "http_headers_helper_env_vars", "oauth_callback_port",
		"oauth_client_id", "oauth_client_secret", "oauth_resource", "oauthClientId",
		"oauthClientSecret", "oauthResource", "requestOptions", "required", "sandbox", "sandboxEnabled",
		"scopes", "sessionless", "startup_timeout_ms", "startup_timeout_sec", "tool_timeout_sec",
		"environment_id", "experimental_environment", "autoApprove", "disabledTools", "oauthScopes", "connectTimeout",
		"headersHelper", "envFile", "dev", "channel_enabled", "channel_reply",
	}
)

// hookKeys and agentKeys are keys only hook or agent specs read. Short
// keys such as `on:` sit one edit from many words, so other kinds do not
// count them.
var (
	hookKeys  = []string{"on", "match", "decision"}
	agentKeys = []string{"can", "maxTurns", "background"}
)

// kindKeys lists the keys a spec of kind reads.
func kindKeys(kind spec.Kind) []string {
	switch kind {
	case spec.KindHook:
		return append(slices.Clone(specKeys), hookKeys...)
	case spec.KindAgent:
		return append(slices.Clone(specKeys), agentKeys...)
	}
	return specKeys
}

// suggestKeys lists the keys a near miss on a spec of kind may be meant
// for: the ones that kind reads. Hooks and MCP servers share the fields
// that launch a program or call a URL. A kind with no group of its own
// is matched against every key.
func suggestKeys(kind spec.Kind) []string {
	switch kind {
	case spec.KindAgent:
		return slices.Concat(sharedSpecKeys, agentSkillSpecKeys, agentKeys)
	case spec.KindSkill, spec.KindCommand:
		return slices.Concat(sharedSpecKeys, agentSkillSpecKeys)
	case spec.KindRule:
		return slices.Concat(sharedSpecKeys, ruleSpecKeys)
	case spec.KindHook:
		return slices.Concat(sharedSpecKeys, hookSpecKeys, mcpSpecKeys, hookKeys)
	case spec.KindMCP:
		return slices.Concat(sharedSpecKeys, hookSpecKeys, mcpSpecKeys)
	}
	return kindKeys(kind)
}

// targetKeys are top-level keys only some targets read. On a project that
// configures none of them they do nothing, so one that is a near miss of
// a portable key still gets flagged there: `glob:` meant as `globs:`.
var targetKeys = map[string][]string{
	"glob":         {"qoder"},
	"mode":         {"kilo", "opencode"},
	"subagent":     {"opencode"},
	"max_turns":    {"gemini"},
	"mcp_servers":  {"gemini"},
	"timeout_mins": {"gemini"},
}

// readByATarget reports whether a target configured here, and one the
// spec reaches, reads key at the top level.
func readByATarget(e spec.Entry, key string, targets []string) bool {
	return slices.ContainsFunc(targetKeys[key], func(t string) bool { return slices.Contains(targets, t) && e.EmitsTo(t) })
}

// commandAllowedToolsTargets write a command's `allowed-tools` into the
// command file. Every other tool's command file has no such field.
var commandAllowedToolsTargets = []string{"claude", "codebuddy", "grok", "junie"}

// commandAllowedToolsWritten reports whether key is a command's
// `allowed-tools` and a target configured here, and one the command
// reaches, writes it. It is then no near miss of `tools`.
func commandAllowedToolsWritten(e spec.Entry, key string, targets []string) bool {
	return e.Kind == spec.KindCommand && key == "allowed-tools" &&
		slices.ContainsFunc(commandAllowedToolsTargets, func(t string) bool { return slices.Contains(targets, t) && e.EmitsTo(t) })
}
