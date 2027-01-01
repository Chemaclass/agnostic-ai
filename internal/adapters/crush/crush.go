// Package crush emits configs for Charm's Crush CLI.
//
// The project-root AGENTS.md is written centrally by `sync` as a slim
// pointer to the source specs (one body shared with every other
// target's entry-point file). Crush reads that file natively for
// project instructions, and rules reach it exclusively through that
// shared entry-point: Crush has no per-rule directory, so this adapter
// never writes rules directly.
//
// Skills emit as one folder per skill under `.agents/skills/<name>/SKILL.md`,
// the first location Crush scans (ahead of `.crush/skills`,
// `.claude/skills`, and `.cursor/skills`). In a folder another target
// also writes, the renderer matches its output byte-for-byte so the
// shared tree dedupes; see userOnly for the fields it adds otherwise. Setting
// `x-crush.user-invocable: true` on a skill adds that flag to its
// frontmatter so the skill also shows up in Crush's command palette
// (ctrl+p); the shared renderer passes any `x-crush` key through
// unchanged, so no crush-specific code path is needed.
//
// MCP servers are configured in the project `crush.json` under the
// `mcp` map: stdio entries render as `{"type": "stdio", "command":
// ..., "args": [...], "env": {...}}`; HTTP and remote entries render
// as `{"type": "http", "url": ..., ...}`; SSE entries keep their own
// `{"type": "sse", "url": ..., ...}` rather than collapsing into http.
// Crush's own config.go declares MCPSSE and MCPHttp as distinct enum
// values, and createTransport (internal/agent/tools/mcp/init.go) routes
// them to two different SDK transports (SSEClientTransport vs
// StreamableClientTransport), so an sse entry emitted as http fails to
// connect rather than merely being mislabelled. Both shapes also accept
// "headers": {...}, "oauth": ..., "oauth_client_id": ...,
// "oauth_client_secret": ..., and "oauth_callback_port": ... (oauth
// fields optional, shipped in Crush v0.87.0). Either transport also
// accepts "disabled": true, "sessionless": true, "enabled_tools":
// [...], and "disabled_tools": [...], all four read from the vendor's
// published schema.json rather than the README, which is the only place
// the MCP property set appears closed. "timeout" is whole seconds in
// Crush and milliseconds in the spec, so sync divides and rounds up;
// `x-crush.timeout` is already seconds and wins. crush.json also holds
// user-managed keys (models, providers, lsp, options); the merge only
// touches the `mcp` key so those survive a sync.
// MCP channel_enabled and channel_reply preserve incoming-message opt-in and
// automatic reply routes (Crush v0.97.0). Only these channel fields also accept
// x-crush overrides; their values are validated against the native schema.
//
// Hooks merge into crush.json alongside MCPs in one write because capture
// checks compare every write to that path. Each event holds flat handlers;
// only tool events accept matchers.
//
// Crush prefers crushrc and still reads the deprecated crush.json format.
// Sync writes JSON and keeps hand-written keys such as options.prompts,
// which Crush supports in JSON from 0.102.0.
//
// Crush reads `./.crushrc`, then `./crushrc`, then
// `$XDG_CONFIG_HOME/crush/crushrc`, merges every legacy `crush.json` /
// `.crush.json` found alongside those paths, with project settings
// overriding user-level ones and crushrc overriding JSON in the same
// directory, and logs a warning whenever a directory holds both. A
// project that also hand-authors a `crushrc` gets that warning against
// our crush.json on every launch; nothing on our side can suppress it.
//
// Ignore specs emit to project-root .crushignore through the shared protected
// writer (outputs.crush.ignore-file overrides the path). Crush v0.94.1
// documents gitignore syntax for this file; import crush reads it back.
package crush

import (
	"fmt"
	"maps"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	target           = "crush"
	defaultSkillsDir = ".agents/skills"
	defaultMCPFile   = "crush.json"
)

const defaultIgnoreFile = ".crushignore"

var caps = emit.Capabilities{
	Target: target,
	// KindRule is declared even though this adapter never writes rules
	// itself: they reach Crush through the shared AGENTS.md entry-point
	// sync writes centrally. KindAgent is absent; Crush has no agent
	// surface, so the unsupported warning is accurate.
	Supports: []spec.Kind{spec.KindSkill, spec.KindRule, spec.KindMCP, spec.KindHook, spec.KindIgnore},
}

// Adapter emits Crush configs.
type Adapter struct{}

// New returns a Crush adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the target identifier.
func (Adapter) Name() string { return target }

func (Adapter) DefaultEntryPointPath() string { return "AGENTS.md" }

func (Adapter) Capabilities() []spec.Kind { return caps.Supports }

func (Adapter) InlinesRulesIntoEntryPoint() bool { return true }

var specVariablePaths = emit.VariablePaths{
	SkillsDir: defaultSkillsDir,
	MCPFile:   defaultMCPFile,
}

func (Adapter) MCPTransports() emit.MCPTransports {
	return emit.MCPTransports{NoWebSocket: true}
}

func (Adapter) SpecVariablePaths() *emit.VariablePaths { return &specVariablePaths }

// Emit writes one native skill folder per skill under .agents/skills/
// and a merged crush.json for MCP servers and lifecycle hooks. The
// project-root AGENTS.md (with rule bodies inlined) is written by
// `sync`, not here.
func (Adapter) Emit(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	skillsDir := emit.OutputSkillsDir(cfg, target, defaultSkillsDir)
	coverage := caps
	coverage.SkillFields = userOnly.Coverage(sess, skillsDir, caps.SkillFields)
	if err := emit.ReportUnsupported(coverage, b, cfg.OnUnsupported, sess); err != nil {
		return err
	}
	if err := sess.WriteIgnoreFile(b.Ignores, target, emit.OutputIgnoreFile(cfg, target, defaultIgnoreFile), dryRun); err != nil {
		return err
	}
	if err := userOnly.WriteFolders(sess, b.Skills, skillsDir, dryRun); err != nil {
		return err
	}
	return emitCrushJSON(sess, b.MCPs, b.Hooks, emit.OutputMCPFile(cfg, target, defaultMCPFile), dryRun)
}

// emitCrushJSON writes (or merges into) crush.json with the `mcp` and
// `hooks` keys, in one MergeJSONFile call (see the package doc for why
// that must stay one call, not two). Routes through
// emit.MergeJSONFile so any pre-existing user-managed keys (models,
// providers, lsp, options, ...) survive the sync; only `mcp` and
// `hooks` are overwritten. No-op when both mcps and hooks render
// empty.
func emitCrushJSON(sess *emit.Session, mcps, hooks []spec.Entry, path string, dryRun bool) error {
	keys := map[string]any{}
	servers, err := buildMCPMap(mcps, sess.Notes())
	if err != nil {
		return err
	}
	if len(servers) > 0 {
		keys["mcp"] = servers
	}
	hooksBlock, err := buildHooksBlockWithSession(sess, hooks, sess.Notes())
	if err != nil {
		return err
	}
	if hooksBlock != nil {
		keys["hooks"] = hooksBlock
	}
	if len(keys) == 0 {
		return nil
	}
	if err := sess.MaterializeNeutralHookScripts(hooks, target, emit.HookScriptsDir(target), dryRun); err != nil {
		return err
	}
	emit.MergeEntriesOf(keys, "mcp")
	return sess.MergeJSONFile(path, keys, dryRun)
}

func buildMCPMap(mcps []spec.Entry, notes *emit.Notes) (map[string]any, error) {
	out := map[string]any{}
	for _, e := range mcps {
		if e.Name == "" {
			continue
		}
		entry := buildMCPEntry(e, notes)
		if len(entry) == 0 {
			continue
		}
		channels, err := channelFields(e)
		if err != nil {
			source := e.Path
			if source == "" {
				source = e.Name
			}
			return nil, fmt.Errorf("crush MCP %s: %w", source, err)
		}
		maps.Copy(entry, channels)
		out[e.Name] = entry
	}
	return out, nil
}

// buildMCPEntry renders one Crush mcp entry. Stdio specs produce a
// command/args/env block tagged `type: "stdio"`. HTTP / SSE / remote
// specs produce a url/headers block; sse keeps its own `type: "sse"`
// tag since Crush routes it to a different transport, while http and
// remote (Crush has no "remote" MCPType of its own) both default to
// `type: "http"`.
//
// Every field here is mapped explicitly rather than merged from a
// generic `x-crush` block. Crush's schema.json sets
// `"additionalProperties": false` on `$defs.MCPConfig`, so a typo in a
// namespaced passthrough would produce a config Crush rejects outright
// rather than one it ignores. Skill frontmatter has no such constraint,
// which is why the shared skill renderer still takes the generic merge.
func buildMCPEntry(e spec.Entry, notes *emit.Notes) map[string]any {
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
		out["type"] = "stdio"
		out["command"] = cmd
		if args := emit.StringSlice(e.Meta["args"]); len(args) > 0 {
			out["args"] = args
		}
		if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
			out["env"] = env
		}
	case "http", "sse", "remote":
		url, _ := e.Meta["url"].(string)
		if url == "" {
			return nil
		}
		// sse keeps its own type: Crush's config.go declares MCPSSE and
		// MCPHttp as distinct enum values, and createTransport routes
		// them to two different SDK transports (SSEClientTransport vs
		// StreamableClientTransport). remote has no native Crush
		// MCPType, so it defaults to http like the untyped case does.
		out["type"] = "http"
		if transport == "sse" {
			out["type"] = "sse"
		}
		out["url"] = url
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
		// OAuth fields, shipped in Crush v0.87.0 ("MCP OAuth
		// implementation"). Passed through verbatim; oauth is a plain
		// bool toggle, callback port keeps whatever numeric type the
		// spec loader decoded (JSON marshaling renders either the same).
		if v, ok := e.Meta["oauth"].(bool); ok {
			out["oauth"] = v
		}
		if v, _ := e.Meta["oauth_client_id"].(string); v != "" {
			out["oauth_client_id"] = v
		}
		if v, _ := e.Meta["oauth_client_secret"].(string); v != "" {
			out["oauth_client_secret"] = v
		}
		if v, ok := e.Meta["oauth_callback_port"]; ok && v != nil {
			out["oauth_callback_port"] = v
		}
	default:
		return nil
	}

	// disabled is Crush's own key, "Whether this MCP server is disabled"
	// (default false), and it was dropped silently until #641: a spec
	// carrying `disabled: true` synced to crush and trae printed a note
	// for trae only, so a user reasonably read the silence as crush
	// honoring the field. It did not.
	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["disabled"] = true
	}
	// sessionless, enabled_tools and disabled_tools round out the
	// documented property set. schema.json: sessionless is "Mark a
	// sessionless MCP server (no Mcp-Session-Id) so Crush skips the
	// subscriptions/listen stream it would otherwise reject" (shipped
	// v0.91.2), enabled_tools is an "Allow list of tools from this MCP
	// server", disabled_tools a "List of tools from this MCP server to
	// disable". All three are properties of MCPConfig itself, not of a
	// transport variant, so none is gated on `type` (#634).
	if sessionless, _ := e.Meta["sessionless"].(bool); sessionless {
		out["sessionless"] = true
	}
	if enabled := emit.StringSlice(e.Meta["enabled_tools"]); len(enabled) > 0 {
		out["enabled_tools"] = enabled
	}
	if disabledTools := emit.StringSlice(e.Meta["disabled_tools"]); len(disabledTools) > 0 {
		out["disabled_tools"] = disabledTools
	}
	if seconds, ok := notes.MCPTimeoutSeconds(target, e, false); ok {
		out["timeout"] = seconds
	}

	return out
}

// url, args: ResolvedURL and ResolvedArgs in https://github.com/charmbracelet/crush/blob/bdcf796cb1ff241b0eb18139071d46a84dc1ee91/internal/config/config.go
func (Adapter) MCPEnvRefForms() emit.MCPEnvRefForms {
	return emit.MCPEnvRefForms{
		Env:      spec.EnvRefDollar,
		Headers:  spec.EnvRefDollar,
		URL:      spec.EnvRefDollar,
		Args:     spec.EnvRefDollar,
		Defaults: true,
		Reading:  spec.EnvRefReading{Unbraced: true},
	}
}
