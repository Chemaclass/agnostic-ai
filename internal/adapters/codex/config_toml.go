package codex

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// renderConfigTOML builds the `.codex/config.toml` body from the captured
// overlay, portable settings, the bundle's MCP entries, and any first-class
// config fields.
// First-class top-level scalars from settings and `outputs.codex.config`
// come first (skipping any key the overlay already defines), then the
// overlay (user-authored keys outside hooks/mcp_servers), then the
// first-class tables, then MCP server tables. The scalars cannot follow the
// overlay: an overlay that ends inside a table would own them.
// Returns "" when there is no valid output to write.
//
// Hooks no longer render here. They land in `.codex/hooks.json` (see
// emitHooksJSON) which natively supports per-hook `timeout` and
// `statusMessage` metadata that the TOML schema discarded.
func renderConfigTOML(settings, mcps []spec.Entry, cfg *config.CodexConfig, writableRoots []string, overlayBody string, overlayKeys map[string]bool, collectors ...*emit.Notes) string {
	notes := emit.FirstNotes(collectors)
	portableModel := notes.SettingsModel(settings, target)
	portableEffort := notes.SettingsEffortLevel(settings, target, nil)
	effectiveCfg := &config.CodexConfig{Model: portableModel, ModelReasoningEffort: portableEffort}
	if cfg != nil {
		copy := *cfg
		if copy.Model == "" {
			copy.Model = portableModel
		}
		if copy.ModelReasoningEffort == "" {
			copy.ModelReasoningEffort = portableEffort
		}
		effectiveCfg = &copy
	}
	// An overlay that sets the table keeps it; TOML forbids a second one.
	if overlayKeys["sandbox_workspace_write"] {
		writableRoots = nil
	}
	hasContent := anyNamedMCP(mcps) || hasCodexConfig(effectiveCfg) || overlayBody != "" || len(writableRoots) > 0
	if !hasContent {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(emit.HeaderBlock(emit.FormatTOML))

	if writeCodexConfigScalars(&sb, effectiveCfg, overlayKeys) {
		sb.WriteString("\n")
	}
	if overlayBody != "" {
		sb.WriteString(overlayBody)
		if !strings.HasSuffix(overlayBody, "\n") {
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}
	if writeCodexConfigTables(&sb, effectiveCfg, overlayKeys) {
		sb.WriteString("\n")
	}
	if len(writableRoots) > 0 {
		sb.WriteString("[sandbox_workspace_write]\n")
		emit.WriteTOMLStringArray(&sb, "writable_roots", writableRoots)
		sb.WriteString("\n")
	}
	writeMCPServers(&sb, mcps, notes)
	return sb.String()
}

// SettingsEffortLevels returns nil: model_reasoning_effort takes any
// string, since the levels depend on the model and client.
func (Adapter) SettingsEffortLevels() []string { return nil }

func hasCodexConfig(cfg *config.CodexConfig) bool {
	if cfg == nil {
		return false
	}
	return cfg.Sandbox != "" || cfg.ApprovalPolicy != "" || cfg.Model != "" ||
		cfg.ModelReasoningEffort != "" || cfg.ModelReasoningSummary != "" ||
		cfg.HistoryPersistence != ""
}

// writeCodexConfigScalars emits the first-class top-level keys from
// settings and `outputs.codex.config`. Keys present in overlayKeys are
// skipped so the overlay's value wins on a conflict; this matches the
// claude adapter's overlay-first layering and keeps TOML duplicate-key
// errors from appearing in the emitted file. Reports whether it wrote any.
func writeCodexConfigScalars(sb *strings.Builder, cfg *config.CodexConfig, overlayKeys map[string]bool) bool {
	if cfg == nil {
		return false
	}
	wrote := false
	for _, field := range []struct{ key, value string }{
		{"model", cfg.Model},
		{"sandbox_mode", cfg.Sandbox},
		{"approval_policy", cfg.ApprovalPolicy},
		{"model_reasoning_effort", cfg.ModelReasoningEffort},
		{"model_reasoning_summary", cfg.ModelReasoningSummary},
	} {
		if field.value != "" && !overlayKeys[field.key] {
			emit.WriteTOMLString(sb, field.key, field.value)
			wrote = true
		}
	}
	return wrote
}

// writeCodexConfigTables emits the first-class tables from
// `outputs.codex.config`, skipping any table the overlay already defines.
// Reports whether it wrote any.
func writeCodexConfigTables(sb *strings.Builder, cfg *config.CodexConfig, overlayKeys map[string]bool) bool {
	if cfg == nil {
		return false
	}
	wrote := false
	if cfg.HistoryPersistence != "" && !overlayKeys["history"] {
		sb.WriteString("\n[history]\n")
		emit.WriteTOMLString(sb, "persistence", cfg.HistoryPersistence)
		wrote = true
	}
	return wrote
}

// configTOMLKinds are the gitignore.commit kinds that write config.toml.
// Only they keep the repo store's absolute path out of it.
var configTOMLKinds = []string{"settings", "mcps"}

// RepoMemoryFiles names config.toml, whose writable_roots holds the repo
// store of personal memory once memory.personal is repo.
func (Adapter) RepoMemoryFiles(cfg *config.Config) []string {
	path := emit.OutputMCPFile(cfg, target, defaultConfigFile)
	if !emit.RepoMemoryFile(cfg, path, configTOMLKinds, target) && !emit.HandoffConfigFile(cfg, path, configTOMLKinds, target) {
		return nil
	}
	return []string{path}
}

// memoryWritableRoots returns the repo store of personal memory when it
// lies outside the checkout, so Codex's workspace-write sandbox lets the
// session save there.
func memoryWritableRoots(sess *emit.Session, cfg *config.Config, path string, dryRun bool) ([]string, error) {
	if !slices.Contains(cfg.Builtins, emit.MemoryBuiltin) || !emit.PersonalMemoryLeavesCheckoutIn(cfg, path, configTOMLKinds, target) {
		return nil, nil
	}
	dir, err := sess.PersonalMemoryDirForIn(cfg, path, configTOMLKinds, target)
	if err != nil {
		return nil, err
	}
	if err := sess.CreateRepoMemoryStore(cfg, dir, dryRun); err != nil {
		return nil, err
	}
	return []string{filepath.ToSlash(dir)}, nil
}

func anyNamedMCP(mcps []spec.Entry) bool {
	for _, m := range mcps {
		if m.Name != "" {
			return true
		}
	}
	return false
}

// Codex's RawMcpServerConfig denies unknown fields in its schema and
// has neither `description` nor `roots`, yet codex-cli 0.166.0 loads a
// table carrying them and ignores both (#2999).
const (
	mcpDescriptionNoOpReason = "a Codex mcp_servers table has no description key"
	mcpRootsNoOpReason       = "a Codex mcp_servers table has no roots key"
)

// NoteDroppedMCPFields buffers one note per spec field that no Codex MCP
// table carries, for the project and the user config alike.
func NoteDroppedMCPFields(mcps []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	descriptions, roots := 0, 0
	for _, m := range mcps {
		if m.Name == "" {
			continue
		}
		if desc, _ := m.Meta["description"].(string); desc != "" {
			descriptions++
		}
		if len(emit.BuildRoots(m.Meta)) > 0 {
			roots++
		}
	}
	notes.FieldNoOp(target, spec.KindMCP, "description", descriptions, mcpDescriptionNoOpReason)
	notes.FieldNoOp(target, spec.KindMCP, "roots", roots, mcpRootsNoOpReason)
}

func writeMCPServers(sb *strings.Builder, mcps []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	// Sort by name for deterministic output.
	sorted := append([]spec.Entry(nil), mcps...)
	slices.SortFunc(sorted, func(a, b spec.Entry) int { return strings.Compare(a.Name, b.Name) })
	for _, m := range sorted {
		if m.Name == "" {
			continue
		}
		if _, dropped := mcpEnvironmentID(m.Meta); dropped != "" {
			notes.Project(fmt.Sprintf("codex mcp %s: experimental_environment: %s has no effect, since Codex now reads environment_id, the ID of a configured executor; set environment_id or remove the key", m.Name, dropped))
		}
		writeMCPServerTable(sb, m, notes, true)
	}
	NoteDroppedMCPFields(mcps, notes)
}

// mcpEnvironmentID returns the `environment_id` to write for an MCP
// server, and the old `experimental_environment` value it drops. Codex
// replaced the `local | remote` key with an executor ID that defaults to
// `local` and ignores the old key, so only `local` keeps its meaning;
// `remote` names no executor (#2976).
func mcpEnvironmentID(meta map[string]any) (id, dropped string) {
	id, _ = meta["environment_id"].(string)
	old, _ := meta["experimental_environment"].(string)
	switch {
	case id != "" || old == "":
		return id, ""
	case old == "local":
		return old, ""
	}
	return "", old
}

const headersHelperEnvVarsKey = "http_headers_helper_env_vars"

// writeHeadersHelperEnvVars writes the host variables the header helper
// may read. An empty list is kept: it clears a grant set in a lower
// layer. Codex honors the key only in a user or administrator entry with
// the URL and an absolute helper path beside it
// (developers.openai.com/codex/config-schema.json).
func writeHeadersHelperEnvVars(sb *strings.Builder, m spec.Entry, notes *emit.Notes, projectEntry bool) {
	var vars []string
	switch raw := m.Meta[headersHelperEnvVarsKey].(type) {
	case []any:
		vars = append([]string{}, emit.StringSlice(raw)...)
		if len(vars) != len(raw) {
			notes.Project(fmt.Sprintf("codex mcp %s: %s keeps only its string items, since Codex reads a list of variable names", m.Name, headersHelperEnvVarsKey))
		}
	case []string:
		vars = append([]string{}, raw...)
	default:
		return
	}
	emit.WriteTOMLStringArray(sb, headersHelperEnvVarsKey, vars)
	if projectEntry {
		notes.Project(fmt.Sprintf("codex mcp %s: %s is written, but Codex reads it only in a user or administrator entry (~/.codex/config.toml), so a project entry grants the helper nothing", m.Name, headersHelperEnvVarsKey))
	}
	helper, _ := m.Meta["http_headers_helper"].(string)
	if helper == "" {
		notes.Project(fmt.Sprintf("codex mcp %s: %s needs an http_headers_helper with an absolute path in the same entry, and none is set", m.Name, headersHelperEnvVarsKey))
	} else if !strings.HasPrefix(helper, "/") && !filepath.IsAbs(helper) {
		notes.Project(fmt.Sprintf("codex mcp %s: %s needs an absolute http_headers_helper path in the same entry, and %q is not one", m.Name, headersHelperEnvVarsKey, helper))
	}
}

// writeMCPServerTable emits one `[mcp_servers.<name>]` table with the
// transport-appropriate keys plus the shared fields in
// writeMCPSharedFields (the spec's `disabled` field maps to Codex's own
// `enabled` key).
//
// The name routes through emit.TOMLKey, the same helper already
// applied to a tool name below. Codex CLI 0.152.0 widened the MCP
// server-name charset to allow `:`, `@`, `/`, and `.`
// (openai/codex#41700, "Support package-style MCP server names"),
// enabling names such as npm:@modelcontextprotocol/server-sequential.
// thinking. A bare, unquoted header for that name is invalid TOML and
// commonly aborts the whole config parse, taking every other MCP
// server down with it (#706).
func writeMCPServerTable(sb *strings.Builder, m spec.Entry, notes *emit.Notes, projectEntry bool) {
	sb.WriteString("[mcp_servers." + emit.TOMLKey(m.Name) + "]\n")

	transport, _ := m.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	switch transport {
	case "stdio":
		emit.WriteTOMLMCPStdioFields(sb, m.Meta)
		writeCodexMCPEnvVars(sb, m.Meta["env_vars"])
		if _, set := m.Meta[headersHelperEnvVarsKey]; set {
			notes.Project(fmt.Sprintf("codex mcp %s: %s is left out, since Codex reads it only on an HTTP server", m.Name, headersHelperEnvVarsKey))
		}
		// cwd is documented for codex (and gemini) stdio servers but is
		// not part of the shared WriteTOMLMCPStdioFields helper: that
		// helper is also used by OpenHands, which has no cwd support
		// confirmed. See #532.
		if cwd, _ := m.Meta["cwd"].(string); cwd != "" {
			emit.WriteTOMLString(sb, "cwd", cwd)
		}
	case "http", "sse":
		emit.WriteTOMLMCPURLField(sb, m.Meta)
		if t, _ := m.Meta["bearer_token_env_var"].(string); t != "" {
			emit.WriteTOMLString(sb, "bearer_token_env_var", t)
		}
		emit.WriteTOMLInlineStringTable(sb, "http_headers", emit.StringMap(m.Meta["headers"]))
		emit.WriteTOMLInlineStringTable(sb, "env_http_headers", emit.StringMap(m.Meta["env_http_headers"]))
		// auth (`oauth` | `chatgpt`) is documented for codex http
		// servers. Passed through verbatim; codex validates the enum
		// itself. See #532.
		if auth, _ := m.Meta["auth"].(string); auth != "" {
			emit.WriteTOMLString(sb, "auth", auth)
		}
		// http_headers_helper is documented "Supported only for locally
		// connected HTTP MCP servers", so it belongs in this branch, not
		// writeMCPSharedFields (which also covers stdio). See #661.
		if helper, _ := m.Meta["http_headers_helper"].(string); helper != "" {
			emit.WriteTOMLString(sb, "http_headers_helper", helper)
		}
		writeHeadersHelperEnvVars(sb, m, notes, projectEntry)
		// scopes and oauth_resource authenticate to an MCP HTTP server,
		// so they land here rather than in writeMCPSharedFields: a
		// stdio server launches locally and has no HTTP OAuth to
		// configure. See #693.
		if scopes := emit.StringSlice(m.Meta["scopes"]); len(scopes) > 0 {
			emit.WriteTOMLStringArray(sb, "scopes", scopes)
		}
		if resource, _ := m.Meta["oauth_resource"].(string); resource != "" {
			emit.WriteTOMLString(sb, "oauth_resource", resource)
		}
	}
	writeMCPSharedFields(sb, m.Meta)
	if transport == "http" || transport == "sse" {
		writeMCPOAuthTable(sb, m.Name, m.Meta)
	}
	writeMCPToolTables(sb, m.Name, m.Meta)
	sb.WriteString("\n")
}

// writeMCPToolTables emits one `[mcp_servers.<id>.tools.<tool>]`
// sub-table per entry in the spec's `tools` map.
//
// `learn.chatgpt.com/docs/config-file/config-reference` documents this
// per-tool table with `output_token_limit` ("Token budget for one MCP
// tool's output, before the standard 20% serialization allowance",
// integer, shipped in codex v0.153.0) and a per-tool approval override.
// Keys pass through verbatim rather than being mapped one by one: the
// table is small, vendor-owned, and gains entries without warning, and
// nothing in the spec vocabulary corresponds to either key. This is the
// same reasoning `roots` already follows for structured nested data.
//
// Called after writeMCPSharedFields, and last in the table, because a
// TOML sub-table header ends the parent table: any scalar written after
// it would land inside the sub-table instead of on the server. Values
// route through emit.WriteTOMLValue, which skips a type it cannot
// render rather than emitting malformed TOML. Before #678 the whole
// block was dropped in silence.
func writeMCPToolTables(sb *strings.Builder, server string, meta map[string]any) {
	tools, _ := meta["tools"].(map[string]any)
	if len(tools) == 0 {
		return
	}
	names := make([]string, 0, len(tools))
	for name := range tools {
		if name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		fields, _ := tools[name].(map[string]any)
		if len(fields) == 0 {
			continue
		}
		keys := slices.Sorted(maps.Keys(fields))
		sb.WriteString("\n[mcp_servers." + emit.TOMLKey(server) + ".tools." + emit.TOMLKey(name) + "]\n")
		for _, k := range keys {
			emit.WriteTOMLValue(sb, k, fields[k])
		}
	}
}

// writeMCPNumberField writes `key = v` only when v decoded as a Go
// numeric type (int, int64, or float64). The vendor documents
// startup_timeout_sec / tool_timeout_sec as `number`, which can be
// fractional, so this skips IntField's int-only conversion rather than
// flooring a value like `2.5` to `2`.
func writeMCPNumberField(sb *strings.Builder, key string, v any) {
	switch v.(type) {
	case int, int64, float64:
		emit.WriteTOMLValue(sb, key, v)
	}
}

// writeMCPOAuthTable emits `[mcp_servers.<name>.oauth]` with
// client_id, callback_url, and callback_port when the spec's `oauth`
// object carries them. Like writeMCPToolTables, this must run after
// every server-level scalar (called from writeMCPServerTable after
// writeMCPSharedFields): a TOML sub-table header ends its parent
// table, so a scalar written after this one would be read as a key of
// the oauth table instead of the server.
// learn.chatgpt.com/docs/config-file/config-reference documents this
// sub-table for an MCP HTTP server; the caller only invokes it on the
// http/sse branch. See #693.
func writeMCPOAuthTable(sb *strings.Builder, server string, meta map[string]any) {
	raw, ok := meta["oauth"].(map[string]any)
	if !ok {
		return
	}
	clientID, _ := raw["client_id"].(string)
	callbackURL, _ := raw["callback_url"].(string)
	callbackPort, hasPort := emit.IntField(raw, "callback_port")
	if clientID == "" && callbackURL == "" && !hasPort {
		return
	}
	sb.WriteString("\n[mcp_servers." + emit.TOMLKey(server) + ".oauth]\n")
	if clientID != "" {
		emit.WriteTOMLString(sb, "client_id", clientID)
	}
	if callbackURL != "" {
		emit.WriteTOMLString(sb, "callback_url", callbackURL)
	}
	if hasPort {
		emit.WriteTOMLValue(sb, "callback_port", callbackPort)
	}
}

// writeCodexMCPEnvVars emits Codex's mixed array form. String entries use
// local environment variables. Inline tables can select local or remote
// executor sourcing with { name, source }.
func writeCodexMCPEnvVars(sb *strings.Builder, raw any) {
	values, ok := raw.([]any)
	if !ok {
		if stringsOnly, ok := raw.([]string); ok {
			values = make([]any, len(stringsOnly))
			for i, value := range stringsOnly {
				values[i] = value
			}
		}
	}
	var rendered []string
	for _, value := range values {
		switch entry := value.(type) {
		case string:
			if entry != "" {
				rendered = append(rendered, `"`+emit.EscapeTOMLBasic(entry)+`"`)
			}
		case map[string]any:
			name, _ := entry["name"].(string)
			source, _ := entry["source"].(string)
			if name == "" || (source != "local" && source != "remote") {
				continue
			}
			rendered = append(rendered, `{ name = "`+emit.EscapeTOMLBasic(name)+`", source = "`+emit.EscapeTOMLBasic(source)+`" }`)
		}
	}
	if len(rendered) > 0 {
		sb.WriteString("env_vars = [" + strings.Join(rendered, ", ") + "]\n")
	}
}

// writeMCPSharedFields emits the keys Codex reads on any transport
// into the current `[mcp_servers.<name>]` table.
//
// The spec's `disabled` field inverts to Codex's own `enabled` key:
// `learn.chatgpt.com/docs/config-file/config-reference` documents
// `mcp_servers.<id>.enabled: boolean`, not `disabled`. Codex parses no
// `disabled` key at all, so writing one here would silently fail to stop
// the server. `enabled` only emits when the spec asks for `disabled:
// true`; Codex's own default (enabled) needs no explicit key.
//
// enabled_tools / disabled_tools are documented on `mcp_servers.<id>`
// with no transport restriction, unlike http_headers_helper, so they
// land here rather than in writeMCPServerTable's http/sse branch. See
// #661.
func writeMCPSharedFields(sb *strings.Builder, meta map[string]any) {
	if disabled, _ := meta["disabled"].(bool); disabled {
		sb.WriteString("enabled = false\n")
	}
	// required has no documented transport restriction: "When true,
	// fail startup/resume if this enabled MCP server cannot
	// initialize." Defaults to false, so only an explicit true writes.
	// See #693.
	if required, _ := meta["required"].(bool); required {
		sb.WriteString("required = true\n")
	}
	// startup_timeout_sec / tool_timeout_sec override Codex's own
	// 10s/60s defaults and are documented in seconds. They read their
	// own, distinctly-named meta keys rather than the spec's shared
	// `timeout` field, which is milliseconds on Claude Code, Gemini,
	// OpenCode, and Qoder: reusing that key here would silently apply
	// the wrong unit. See #693.
	if v, ok := meta["startup_timeout_sec"]; ok {
		writeMCPNumberField(sb, "startup_timeout_sec", v)
	}
	// startup_timeout_ms is the vendor's own alias, "Alias for
	// startup_timeout_sec in milliseconds". Emitted as its own key
	// rather than converted: config.toml is rewritten each sync, so a
	// hand-authored ms value we do not write back is a value the next
	// sync deletes. See #735.
	if v, ok := meta["startup_timeout_ms"]; ok {
		writeMCPNumberField(sb, "startup_timeout_ms", v)
	}
	if v, ok := meta["tool_timeout_sec"]; ok {
		writeMCPNumberField(sb, "tool_timeout_sec", v)
	}
	if mode, _ := meta["default_tools_approval_mode"].(string); mode != "" {
		emit.WriteTOMLString(sb, "default_tools_approval_mode", mode)
	}
	if tools := emit.StringSlice(meta["enabled_tools"]); len(tools) > 0 {
		emit.WriteTOMLStringArray(sb, "enabled_tools", tools)
	}
	if tools := emit.StringSlice(meta["disabled_tools"]); len(tools) > 0 {
		emit.WriteTOMLStringArray(sb, "disabled_tools", tools)
	}
	if id, _ := mcpEnvironmentID(meta); id != "" {
		emit.WriteTOMLString(sb, "environment_id", id)
	}
}

// UserMCPServerTables renders each MCP server as its `[mcp_servers.<name>]`
// table text, subtables included, keyed by server name, the same text the
// project config.toml carries.
func (Adapter) UserMCPServerTables(mcps []spec.Entry, collectors ...*emit.Notes) map[string]string {
	out := map[string]string{}
	for _, m := range mcps {
		if m.Name == "" {
			continue
		}
		var sb strings.Builder
		writeMCPServerTable(&sb, m, emit.FirstNotes(collectors), false)
		out[m.Name] = sb.String()
	}
	return out
}

func notePreservedMemoryRoot(sess *emit.Session, cfg *config.Config, path string, collectors ...*emit.Notes) error {
	notes := emit.FirstNotes(collectors)
	if !cfg.RepoPersonalMemory() || !slices.Contains(cfg.Builtins, emit.MemoryBuiltin) {
		return nil
	}
	data, err := os.ReadFile(path)
	if emit.IsAbsent(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if strings.Contains(string(data), emit.ProvenanceMarker) {
		return nil
	}
	dir, err := sess.PersonalMemoryDir(cfg, ".")
	if err != nil {
		return err
	}
	var doc struct {
		SandboxWorkspaceWrite struct {
			WritableRoots []string `toml:"writable_roots"`
		} `toml:"sandbox_workspace_write"`
	}
	if _, err := toml.Decode(string(data), &doc); err == nil {
		for _, root := range doc.SandboxWorkspaceWrite.WritableRoots {
			rel, err := filepath.Rel(root, dir)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil
			}
		}
	}
	notes.Project(fmt.Sprintf("codex: %s stays as you wrote it; to let Codex save personal memory, add %q to sandbox_workspace_write.writable_roots, keeping its other entries", filepath.ToSlash(path), filepath.ToSlash(dir)))
	return nil
}
