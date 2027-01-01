package adapters

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Entry points and rules.

// alwaysOnRuler identifies rule files the tool reads in every session. Without it, none are treated as always on.
type alwaysOnRuler interface {
	AlwaysOnRule(r spec.Entry) bool
}

// entryPointPathDeclarer declares the default instructions file. Without it, there is no default path.
type entryPointPathDeclarer interface {
	DefaultEntryPointPath() string
}

// entryPointRuleImporter names the rule directory imported in the instructions file. Without it, there is no directory import.
type entryPointRuleImporter interface {
	RulesImportDir(*config.Config) string
}

// entryPointRuleInliner reports whether rules go inline in the instructions file. Without it, rules are kept out of the inline block.
type entryPointRuleInliner interface {
	InlinesRulesIntoEntryPoint() bool
}

// entryPointRuleReader reports whether the tool loads rules from the instructions file. Without it, rules are not assumed to load there.
type entryPointRuleReader interface {
	LoadsEntryPointRules(*config.Config) bool
}

// fileImportReader reports whether the tool follows file imports in instructions. Without it, imports are treated as unsupported.
type fileImportReader interface {
	SupportsFileImports() bool
}

// gitignoreHinter lists extra native paths to ignore. Without it, the adapter adds no ignore hints.
type gitignoreHinter interface {
	GitignoreHints(cfg *config.Config) []string
}

// nativeOverviewer lists native artifacts for the instructions overview. Without it, there is no native section.
type nativeOverviewer interface {
	NativeArtifacts(cfg *config.Config) []NativeArtifact
}

// pathRuleEntryPointDeclarer names the instructions file for path-scoped rules. Without it, no such path is declared.
type pathRuleEntryPointDeclarer interface {
	PathRuleEntryPoint() string
}

// referenceFormDeclarer maps agent and skill references to native forms. Without it, there are no native forms.
type referenceFormDeclarer interface {
	ReferenceForms() map[string]string
}

// rulesFileWriter reports whether the adapter writes a configured rules file. Without it, that output is unsupported.
type rulesFileWriter interface {
	WritesRulesFile() bool
}

// scopeCapabilityDeclarer declares how the tool reads scoped instructions. Without it, there is no scoped document or reader declaration.
type scopeCapabilityDeclarer interface {
	ScopeCapabilities() emit.ScopeCapabilities
}

// specVariablePathDeclarer declares native paths supplied as spec variables. Without it, no native paths are added.
type specVariablePathDeclarer interface {
	SpecVariablePaths() *emit.VariablePaths
}

// Skills and commands.

// commandCoverage declares which command fields the tool drops. Without it, no target-specific field drops are reported.
type commandCoverage interface {
	CommandFieldCoverage() emit.CommandFieldCoverage
}

// CommandEmitter writes standalone native command files. Without it, user-level command emission fails as unsupported.
type CommandEmitter interface {
	EmitCommands(sess *Session, commands []spec.Entry, dir string, dryRun bool) error
}

// commandNamespacer reports whether command names keep their namespaces. Without it, names are flattened.
type commandNamespacer interface {
	NamespacedCommands() bool
}

// ManualOnlySkillReader reports whether an explicit invocation policy lives outside the skill file. Without it, no separate marker is checked.
type ManualOnlySkillReader interface {
	SkillInvocationPolicySet(skill spec.Entry) bool
}

// skillNotesRenderer renders skill Markdown with a notes collector. Without it, SkillRenderer or the shared renderer supplies the Markdown.
type skillNotesRenderer interface {
	SkillMarkdownInto(*emit.Notes, spec.Entry) string
}

// SkillRenderer renders skill Markdown. Without it and a notes-aware renderer, the shared renderer is used.
type SkillRenderer interface {
	SkillMarkdown(skill spec.Entry) string
}

// skillRestrictionValidator checks tool restrictions across a bundle of skills. Without it, that adapter check is skipped.
type skillRestrictionValidator interface{ ValidateSkillTools([]spec.Entry) error }

// SkillSidecarRenderer renders additional files beside SKILL.md. Without it, no sidecars are written.
type SkillSidecarRenderer interface {
	SkillSidecars(skill spec.Entry) (map[string]string, error)
}

// skillToolTranslator maps portable skill tools to native names. Without it, shared skill coverage applies.
type skillToolTranslator interface {
	SkillAllowedTools(spec.Entry) ([]string, []string)
}

// skillValidator checks one skill before rendering. Without it, there is no adapter-specific validation.
type skillValidator interface {
	ValidateSkill(skill spec.Entry) error
}

// Agents.

// agentCapabilityTranslator maps an agent tool rule to native names. Without it, translation uses the shared rules and tool table.
type agentCapabilityTranslator interface {
	TranslateAgentCapability(rule string) ([]string, bool)
}

// agentCoverage declares supported agent fields. Without it, user sync uses the shared read-only agent note.
type agentCoverage interface {
	AgentCoverage() emit.Capabilities
}

// AgentEffortSettings returns per-agent effort settings keyed by agent name. Without it, there are no separate effort settings.
type AgentEffortSettings interface {
	AgentEffortLevels(agents []spec.Entry) map[string]string
}

// AgentEmitter writes standalone native agent definitions. Without it, user-level agent emission fails as unsupported.
type AgentEmitter interface {
	EmitAgents(sess *Session, agents []spec.Entry, dir string, dryRun bool) error
}

// agentWideningReporter reports broader native agent grants during user sync. Without it, there is no adapter-specific report.
type agentWideningReporter interface {
	ReportAgentWidening(agents []spec.Entry, mode string, notes *emit.Notes) error
}

// capabilityWidener lists extra scope changes made by native agent tool names. Without it, only the shared widening checks apply.
type capabilityWidener interface{ CapabilityWidening([]string) []string }

// foreignClaudeModelDeclarer lists Claude model names the target cannot load. Without it, no model is flagged by this check.
type foreignClaudeModelDeclarer interface {
	ForeignClaudeModels() []string
}

// MCP.

// agentMCPInliner describes and renders inline agent MCP servers. Without it, agent-only servers are omitted.
type agentMCPInliner interface {
	AgentMCPForm() emit.AgentMCPForm
	// AgentMCPServers renders mcps as the agent file's inline server
	// definitions, keyed by server name.
	AgentMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any
}

// CheckedUserMCPRenderer renders user MCP servers and reports invalid output. Without it, user sync tries UserMCPRenderer.
type CheckedUserMCPRenderer interface {
	CheckedUserMCPServers(mcps []spec.Entry, notes *emit.Notes) (map[string]any, error)
}

// mcpCommandListAccepter reports whether MCP can launch a list of command words. Without it, command lists are unsupported.
type mcpCommandListAccepter interface {
	AcceptsMCPCommandList() bool
}

// mcpTransportDeclarer declares how MCP treats a spec's `type`. Without it, stdio, http, sse and ws are all written by their portable name.
type mcpTransportDeclarer interface {
	MCPTransports() emit.MCPTransports
}

// mcpEnvRefDeclarer declares native MCP environment reference forms. Without it, there are no target-specific forms.
type mcpEnvRefDeclarer interface {
	MCPEnvRefForms() emit.MCPEnvRefForms
}

// mcpLaunchViewer declares how MCP reads native URL and argument overrides. Without it, the top-level values apply.
type mcpLaunchViewer interface {
	MCPLaunchView() emit.MCPLaunchView
}

// mcpReferenceRewriter rewrites MCP environment references itself. Without it, shared rewriting uses the declared reference forms.
type mcpReferenceRewriter interface {
	RewriteMCPReferences([]spec.Entry, *emit.Notes) []spec.Entry
}

// userArrayCanonicalizer normalizes a native user record for comparison. Without it, the original record is compared.
type userArrayCanonicalizer interface {
	CanonicalUserArrayRecord(string, map[string]any) any
}

// userMCPArrayIdentityValidator validates native identities for user MCP array records. Without it, no target-specific identity check runs.
type userMCPArrayIdentityValidator interface {
	UserMCPArrayIdentities([]map[string]any) (map[string]string, error)
}

// UserMCPArrayRenderer renders native user MCP records stored in a TOML array. Without it, no array records are produced.
type UserMCPArrayRenderer interface {
	UserMCPArrayRecords([]spec.Entry, *emit.Notes) ([]map[string]any, error)
}

// UserMCPRenderer renders native user MCP servers keyed by name. Without either map renderer, user sync has no map output.
type UserMCPRenderer interface {
	UserMCPServers(mcps []spec.Entry, notes *emit.Notes) map[string]any
}

// UserMCPTableRenderer renders native user MCP servers as TOML tables. Without it, that table output is unavailable.
type UserMCPTableRenderer interface {
	UserMCPServerTables(mcps []spec.Entry, notes *emit.Notes) map[string]string
}

// Hooks.

// HookAccepter reports why a target would refuse a hook. Without it, agnostic-ai cannot tell if the hook runs.
type HookAccepter interface {
	// AcceptsHook returns why the target would not run the hook whose
	// spec fields are meta as written, or "" when it would.
	AcceptsHook(meta map[string]any) string
}

// HookEventSource lists native hook events. Without it, the target adds no events to the CLI registry.
type HookEventSource interface {
	HookEvents() []string
}

// hookHandlerKeyDeclarer lists keys native hook handlers read. Without it, no extra handler keys are declared.
type hookHandlerKeyDeclarer interface {
	NativeHookHandlerKeys() []string
}

// HookMatcherCoverer recognizes equivalent native hook matchers. Without it, matchers must be identical.
type HookMatcherCoverer interface {
	// HookMatcherCovers reports whether the native matcher can be what
	// the target wrote for a spec declaring the spec matcher.
	HookMatcherCovers(native, spec string) bool
}

// hookPathDeclarer declares hook paths and their project-root variable. Without it, there are no target-specific hook paths.
type hookPathDeclarer interface {
	HookPaths() emit.HookPaths
}

// HookFileProvider names the native hook file. Without it, HookFile returns an empty path.
type HookFileProvider interface {
	HooksFile(cfg *config.Config, hook, event string) string
}

// HookRunDocumentProvider renders a native hook document for the shared parser. Without it, the parser receives an empty document.
type HookRunDocumentProvider interface {
	HookRunDocument(cfg *config.Config, h spec.Entry, notes *emit.Notes) ([]byte, error)
}

// HookRunHandlerProvider returns the native handlers directly. Without it, the shared parser reads the hook document.
type HookRunHandlerProvider interface {
	HookRunHandlers(cfg *config.Config, h spec.Entry, notes *emit.Notes) ([]hookrun.Handler, error)
}

// UserHookArrayRenderer renders native user hook records after script relocation. Without it, no array records are produced.
type UserHookArrayRenderer interface {
	UserHookRecords([]spec.Entry, string) ([]map[string]any, error)
}

// userHookPlatformRenderer extends UserHookArrayRenderer with platform-specific rendering. Without it, UserHookArrayRenderer supplies the records.
type userHookPlatformRenderer interface {
	UserHookRecordsForPlatform([]spec.Entry, string, string, *emit.Notes) ([]map[string]any, error)
}

// Settings and permissions.

// claudeSyntaxDeclarer declares which Claude Code syntax the tool expands. Without it, no Claude-specific syntax is treated as supported.
type claudeSyntaxDeclarer interface {
	ClaudeSyntaxSupport() emit.ClaudeSyntaxSupport
}

// permissionCapabilityTranslator maps a permission rule to native forms. Without it, translation uses shared rules and the tool table where applicable.
type permissionCapabilityTranslator interface {
	TranslatePermission(list, rule string) ([]string, bool)
}

// permissionContextTranslator maps a permission in the context of other settings. Without it, shared permission translation and override handling apply.
type permissionContextTranslator interface {
	TranslatePermissionContext(list, rule string, entry spec.Entry, settings []spec.Entry, cfg *config.Config) emit.CapabilityTranslation
}

// protectedPathsCoverage describes how the tool enforces protected paths. Without it, protected paths are advisory.
type protectedPathsCoverage interface {
	ProtectedPaths() (enforcement, reason string)
}

// SettingsEffortAccepter lists accepted repository effort levels. Without it, repository effort is unsupported.
type SettingsEffortAccepter interface {
	// SettingsEffortLevels lists the values that key accepts. Nil
	// accepts any non-empty string.
	SettingsEffortLevels() []string
}

// SpecFileRenderer reports whether the adapter renders a source file under the current config. Without it, the caller applies no adapter-specific file filter.
type SpecFileRenderer interface {
	RendersSpecFile(spec.Entry, *config.Config, string) bool
}

// specRefuser reports a known refusal before emission. Without it, no adapter-specific refusal is checked.
type specRefuser interface {
	RefuseSpecs(b spec.Bundle, cfg *config.Config) error
}

// toolCapabilityProvider declares a native tool table. Without it, no table lookup or reverse translation is available.
type toolCapabilityProvider interface {
	ToolCapabilities() emit.ToolCapabilityTable
}

// Memory.

// NativeMemoryStorer names the tool’s default memory store for a project. Without it, no native store is reported.
type NativeMemoryStorer interface {
	// NativeMemoryDir returns the store the tool uses for the project at
	// root when no setting moves it.
	NativeMemoryDir(root string) (string, error)
}

// nativePersonalMemory names the active native store used for the shared personal index. Without it, no native directory is reported.
type nativePersonalMemory interface {
	NativePersonalMemoryDir(sess *Session, cfg *config.Config, root string) (string, error)
}

// RepoMemoryFiler lists native files that can hold repo memory. Without it, no extra files are ignored for that store.
type RepoMemoryFiler interface {
	// RepoMemoryFiles names those files, from the shared config alone.
	RepoMemoryFiles(cfg *config.Config) []string
}
