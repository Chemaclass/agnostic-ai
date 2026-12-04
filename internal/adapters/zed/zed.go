// Package zed emits configs for the Zed editor's agent.
//
// Zed 1.4.2 retired its rules library in favor of Agent Skills: one
// folder per skill at `.agents/skills/<name>/SKILL.md` (the cross-tool
// path Codex and Amp share) with bundled assets.
//
// Always-on project instructions live in the root `.rules`, written
// centrally by `sync` as a slim pointer body with rule bodies inlined.
// `.rules` rather than `AGENTS.md` because Zed reads "the first
// matching file in this list" (zed.dev/docs/ai/instructions), first
// match wins with no merge: `.rules`, `.cursorrules`, `.windsurfrules`,
// `.clinerules`, `.github/copilot-instructions.md`, `AGENT.md`,
// `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`. Copilot's entry-point at rank
// 5 carries a pointer body only and outranks AGENTS.md at rank 7, so a
// project syncing both targets used to hand Zed a file with no rules in
// it at all (target-audit 2026-08-27, #624). Rank 1 cannot be
// shadowed. Zed calls `.rules` a compatibility instruction file and
// AGENTS.md its primary one, so a Zed release dropping `.rules` moves
// this back; see the target-audit watch list for zed.
//
// When `outputs.zed.rules-file` is set, this adapter instead writes the
// legacy merged rules document at that path (agent bodies included) and
// the central pointer-body write is skipped, so pointing it at `.rules`
// replaces the entry-point rather than colliding with it.
//
// MCP servers are configured in `.zed/settings.json` under the
// `context_servers` key (note: not `mcpServers`), with a flat
// `command`/`args`/`env` shape for stdio and a native `url`/`headers`
// shape for remote (HTTP / SSE) servers. A spec's `disabled: true`
// emits as Zed's own `enabled: false`; see buildContextServer for the
// vendor source, which is Zed's Rust settings struct rather than its
// MCP doc page.
//
// When `outputs.zed.tasks-file` is set, hook specs additionally emit
// as Zed Tasks (https://zed.dev/docs/tasks). WorktreeCreate writes
// `hooks: ["create_worktree"]`, so the task runs after Zed creates a
// linked Git worktree in a trusted project; restricted mode skips it
// (https://zed.dev/docs/worktree-trust). Other hooks become on-demand
// tasks; Zed Tasks has no agent session or tool callbacks. Other
// documented task fields pass through under `x-zed`, and `import zed`
// captures them back.
//
// Skill names must contain 1-64 lowercase alphanumeric characters separated
// by single hyphens. Invalid names fail before output is written.
package zed

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target              = "zed"
	defaultSkillsDir    = ".agents/skills"
	defaultMCPFile      = ".zed/settings.json"
	zedMCPKey           = "context_servers"
	worktreeCreateEvent = "WorktreeCreate"
)

var caps = emit.Capabilities{
	Target:   target,
	Supports: []spec.Kind{spec.KindAgent, spec.KindSkill, spec.KindRule, spec.KindMCP, spec.KindHook},
}

// userOnly is how Zed keeps a skill out of the agent's catalog while it
// stays a slash command (zed.dev/docs/ai/skills#disable-model-invocation).
var userOnly = emit.UserOnlySkill{
	Target: target,
	Keys:   []string{"disable-model-invocation"},
	Values: map[string]any{"disable-model-invocation": true},
}

// skillNameRule is Zed's documented skill identifier constraint. The
// same rule holds for OpenCode, so it lives behind emit.ValidateNames
// rather than in two adapters (#857).
var skillNameRule = emit.NameRule{
	Pattern: regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`),
	MaxLen:  64,
	Rule:    "contain 1-64 lowercase letters or digits with single hyphen separators",
}

// Adapter emits Zed configs.
type Adapter struct{}

// New returns a Zed adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

// .rules comes first in Zed's lookup order, ahead of Copilot's instruction file.
func (Adapter) DefaultEntryPointPath() string { return ".rules" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) WritesRulesFile() bool { return true }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

var specVariablePaths = emit.VariablePaths{
	SkillsDir: defaultSkillsDir,
	MCPFile:   defaultMCPFile,
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

func (Adapter) HookEvents() []string { return []string{worktreeCreateEvent} }

func (Adapter) RendersSpecFile(e spec.Entry, cfg *config.Config, _ string) bool {
	switch e.Kind {
	case spec.KindAgent:
		return emit.OutputRulesFile(cfg, target, "") != ""
	case spec.KindHook:
		cmd, _ := e.Meta["command"].(string)
		return emit.OutputTasksFile(cfg, target, "") != "" && cmd != ""
	default:
		return true
	}
}

// RefuseSpecs rejects a skill name Zed does not load.
func (Adapter) RefuseSpecs(b spec.Bundle, _ *config.Config) error {
	return emit.ValidateNames(b.Skills, target, "skill", skillNameRule)
}

// SkillMarkdown renders s with the field that keeps it user-run.
func (Adapter) SkillMarkdown(s spec.Entry) string { return userOnly.Markdown(s) }

// Emit writes one native skill folder per skill under .agents/skills/,
// the legacy merged rules document when opted in via
// outputs.zed.rules-file, Zed Tasks when outputs.zed.tasks-file is set,
// and `.zed/settings.json` with the `context_servers` map when MCP
// entries exist. The root `.rules` entry-point (with rule bodies
// inlined) is written by `sync`, not here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	coverage := caps
	coverage.SkillFields = userOnly.Coverage(sess, skillsDir, caps.SkillFields)
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := (Adapter{}).RefuseSpecs(b, cfg); err != nil {
		return err
	}
	if err := userOnly.WriteFolders(sess, b.Skills, skillsDir, dryRun); err != nil {
		return err
	}
	// Agents have no per-agent surface in current Zed; only the legacy
	// merged document carries their bodies.
	if emit.OutputRulesFile(cfg, target, "") == "" {
		sess.Notes().CoverageGap(target, spec.KindAgent, len(b.Agents), "outputs.zed.rules-file")
	}
	if err := sess.EmitLegacyRulesFile(b, cfg, target, emit.MergedOpts{
		Title:              "Project rules",
		AgentSectionPrefix: "Agent: ",
	}, dryRun); err != nil {
		return err
	}
	if err := emitTasks(sess, b.HooksFor(target), emit.OutputTasksFile(cfg, target, ""), dryRun); err != nil {
		return err
	}
	return emitContextServers(sess, b.MCPs, emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun)
}

// emitTasks writes one Zed Task per hook spec into the configured
// tasks JSON file. No-op when the tasks-file is unset, so existing
// setups are unaffected. Each hook becomes a `sh -c "<command>"` task
// whose label is the hook's name; the description (when present)
// prefixes the label so it shows up in the command palette. Any other
// documented Zed Task field passes through verbatim when declared
// under `x-zed` (see the package doc for why this is a generic merge,
// not an enumerated field list).
func emitTasks(sess *emit.Session, hooks []spec.Entry, path string, dryRun bool) error {
	if path == "" {
		sess.Notes().CoverageGap(target, spec.KindHook, len(hooks), "outputs.zed.tasks-file")
		return nil
	}
	if len(hooks) == 0 {
		return nil
	}
	tasks := make([]map[string]any, 0, len(hooks))
	for _, h := range hooks {
		cmd, _ := h.Meta["command"].(string)
		args := emit.HookArgs(target, h.Meta)
		cmd = emit.RewriteNeutralHookPath(emit.RewriteHookRoot(cmd, target, h.Meta), emit.HookScriptsDir(target), len(args) > 0)
		if cmd == "" {
			continue
		}
		if err := sess.MaterializeNeutralHookScripts([]spec.Entry{h}, target, emit.HookScriptsDir(target), dryRun); err != nil {
			return err
		}
		label := h.Name
		if d := h.Description(); d != "" {
			label = h.Name + " — " + d
		}
		task := map[string]any{
			"label":   label,
			"command": "sh",
			"args":    []string{"-c", emit.ExecFormCommand(cmd, args)},
		}
		native, _ := emit.CustomTargetMeta(h.Meta, target)
		hooks := emit.StringSlice(native["hooks"])
		if event, _ := h.Meta["event"].(string); event == worktreeCreateEvent && !containsString(hooks, "create_worktree") {
			hooks = append([]string{"create_worktree"}, hooks...)
		}
		if len(hooks) > 0 {
			task["hooks"] = hooks
		}
		env, _ := native["env"].(map[string]any)
		task["env"] = emit.WithHookTarget(env, any(target))
		var keys []string
		emit.MergeCustomTargetMeta(task, &keys, h.Meta, target, "label", "command", "args", "hooks", "env")
		tasks = append(tasks, task)
	}
	if len(tasks) == 0 {
		return nil
	}
	raw, err := emit.MarshalJSONIndent(tasks)
	if err != nil {
		return fmt.Errorf("marshal zed tasks: %w", err)
	}
	return sess.WriteFile(path, string(raw)+"\n", dryRun)
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

// emitContextServers writes (or merges into) .zed/settings.json with
// the `context_servers` map. Routes through emit.MergeJSONFile so any
// pre-existing user-managed Zed settings survive the sync; only
// `context_servers` is overwritten.
func emitContextServers(sess *emit.Session, mcps []spec.Entry, path string, dryRun bool) error {
	servers := buildContextServers(mcps)
	if len(servers) == 0 {
		return nil
	}
	return sess.MergeJSONFile(path, map[string]any{zedMCPKey: emit.MergeJSONEntries(servers)}, dryRun)
}

func buildContextServers(mcps []spec.Entry) map[string]any {
	out := map[string]any{}
	for _, e := range mcps {
		if e.Name == "" {
			continue
		}
		entry := buildContextServer(e)
		if entry == nil {
			continue
		}
		out[e.Name] = entry
	}
	return out
}

// buildContextServer renders one Zed context_server entry. Stdio specs
// produce a flat `command`/`args`/`env` block; HTTP / SSE specs produce
// a native `url`/`headers` block. Both shapes match Zed's current
// `context_servers` schema (https://zed.dev/docs/ai/mcp).
//
// A spec's `disabled: true` maps to Zed's own `enabled: false`. Zed
// defaults the key to true, so an enabled server gets no key at all,
// the same convention the codex, kilo, and opencode adapters use for
// their own `enabled` fields. The toggle is file-backed, not UI-only:
// every variant of `ContextServerSettingsContent` in
// crates/settings_content/src/project.rs carries `/// Whether the
// context server is enabled.` over `#[serde(default = "default_true")]
// enabled: bool`, and `context_servers` is a field of
// `ProjectSettingsContent`, the struct `.zed/settings.json`
// deserializes into (target-audit 2026-08-27, #641).
//
// zed.dev/docs/ai/mcp names none of this, which is why every earlier
// audit missed it: the only `enabled`-family key on that page is
// `enable_all_context_servers`, an agent-profile key rather than a
// per-server one. The same source carries three more per-server fields
// the docs omit (`timeout` on either transport, `oauth` on an HTTP
// server, `remote` on stdio and extension servers); those reach the
// file through `x-zed` rather than a top-level mapping, since no other
// target documents a same-named field with the same meaning. `timeout`
// is on both because the Stdio variant `#[serde(flatten)]`s
// `ContextServerCommand`, which carries "/// Timeout for tool calls in
// seconds. Defaults to 60 if not specified." (target-audit 2026-09-11,
// #737).
func buildContextServer(e spec.Entry) map[string]any {
	transport, _ := e.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	out := map[string]any{}

	switch transport {
	case "stdio":
		cmd, _ := e.Meta["command"].(string)
		if cmd == "" {
			return nil
		}
		out["command"] = cmd
		if args := emit.StringSlice(e.Meta["args"]); len(args) > 0 {
			out["args"] = args
		}
		if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
			out["env"] = env
		}
	case "http", "sse":
		url, _ := e.Meta["url"].(string)
		if url == "" {
			return nil
		}
		out["url"] = url
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
	default:
		return nil
	}

	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["enabled"] = false
	}
	var keys []string
	emit.MergeCustomTargetMeta(out, &keys, e.Meta, target, mcpBuiltKeys...)

	return out
}

// mcpBuiltKeys are the server keys the MCP builder writes itself, so an
// `x-zed` value never overrides them.
var mcpBuiltKeys = []string{
	"command", "args", "env", "url", "headers", "enabled",
}

// MCPLaunchView reports the `url` and `args` values the MCP builder
// copies from `x-<target>` as written.
func (Adapter) MCPLaunchView() emit.MCPLaunchView {
	return emit.MCPLaunchView{Passthrough: emit.LaunchPassthrough(mcpBuiltKeys...)}
}
