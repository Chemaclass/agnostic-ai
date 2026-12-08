package emit

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// MCPSchema picks the JSON shape used by the target tool.
type MCPSchema int

const (
	// MCPSchemaServersMap wraps entries under {"mcpServers": {...}}.
	// Used by Claude Code (.mcp.json) and Cursor (.cursor/mcp.json).
	MCPSchemaServersMap MCPSchema = iota
	// MCPSchemaVSCodeServers wraps entries under {"servers": {...}} and
	// requires a `type` field per server. Used by VS Code / GitHub Copilot.
	MCPSchemaVSCodeServers
	// MCPSchemaServersMapNoType is MCPSchemaServersMap without the remote
	// transport discriminant, for a vendor whose schema has no `type`
	// field at all and no other divergence from the standard shape. Warp
	// was originally the case: its remote-server table documents only
	// `url` and `headers`, and one tab covers "Streamable HTTP or SSE
	// Server (URL)", so the transport is never named in config (#592).
	//
	// Targets whose vendor omits `type` but whose entry shape also
	// diverges (antigravity's `serverUrl`, trae's field set, windsurf's
	// `transport` key) keep their own builder instead. This variant is for
	// the case where only the discriminant differs. Warp itself moved
	// into that group once its stdio table needed a `working_directory`
	// field mapped from the spec's `cwd` (#606), so no adapter currently
	// selects this variant; it stays available for the next vendor whose
	// schema omits `type` and diverges no further.
	MCPSchemaServersMapNoType
)

// MCPOption gates an optional, target-scoped field in the shared
// MCPSchemaServersMap builder. Kept separate from MCPSchema because the
// same schema (and therefore the same JSON wrapper shape) is shared by
// several targets whose vendor docs disagree on which extra per-server
// fields exist.
type MCPOption func(*mcpOptions)

type mcpOptions struct {
	notes            *Notes
	cursorExtras     bool
	stdioCWD         bool
	claudeExtras     bool
	junieTimeout     bool
	junieOAuth       bool
	kiroExtras       bool
	vscodeExtras     bool
	factoryExtras    bool
	copilotCLIExtras bool
	copilotCLIEnums  map[string][]string
}

// WithCopilotCLIMCPExtras turns on native client settings and the `tools` allowlist
// Copilot CLI documents (`timeout`, `deferTools`, `filterMapping`,
// `slowConnectionThresholdMs`, local `cwd` and `disableToolCache`, and
// remote `oauthClientId`, `oauthScopes`, `oauthPublicClient`,
// `oauthGrantType` and `oidc`, each type-checked) for its own MCP config:
//
//	"Next to Tools, specify which tools from the server should be
//	available. Enter `*` to include all tools, or provide a
//	comma-separated list of tool names (no quotes needed). The default
//	is `*`."
//
// (docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers),
// whose configuration-file example carries `"tools": ["*"]` on both
// the local and the http server. Without a route here a user could not
// narrow a 40-tool server down to the two tools they want, and
// `.github/mcp.json` is a whole-document write, so a hand-added array
// was deleted by the next sync (target-audit 2026-09-19, #888).
//
// Copilot-scoped, and the key name is the reason. Codex also has a
// `tools` key and it is a different thing entirely: a map of per-tool
// sub-tables carrying `output_token_limit` and `approval_mode`, not a
// list of names. Sharing this would put one shape under the other's
// key.
func WithCopilotCLIMCPExtras(enums map[string][]string) MCPOption {
	return func(o *mcpOptions) {
		o.copilotCLIExtras = true
		o.copilotCLIEnums = enums
	}
}

// WithCursorMCPExtras turns on Cursor-only MCP fields (`envFile` on
// stdio servers, an `auth` object on remote servers, and an explicit
// `"type": "stdio"` discriminant) in the shared
// MCPSchemaServersMap builder. This builder also serves Claude Code,
// Kiro, Junie, Qoder, Factory, and Copilot's root-mcp-file mirror; none
// of their vendor docs mention either field, so the option keeps them
// opt-in per caller rather than always-on for every MCPSchemaServersMap
// target. cursor.com/docs/mcp.md: "envFile ... Path to an environment
// file to load more variables" (stdio only) and "Add an `auth` object
// to remote server entries that use `url`" (target-audit 2026-09-03,
// #661). The same page's stdio field table marks `type` required
// ("**type** | Yes | Server connection type"), while Claude Code
// documents the opposite, so the discriminant rides this option too
// (target-audit 2026-09-19, #895).
func WithCursorMCPExtras() MCPOption {
	return func(o *mcpOptions) { o.cursorExtras = true }
}

func WithMCPStdioCWD() MCPOption {
	return func(o *mcpOptions) { o.stdioCWD = true }
}

// WithJunieMCPTimeout preserves request timeouts in milliseconds.
func WithJunieMCPTimeout() MCPOption {
	return func(o *mcpOptions) { o.junieTimeout = true }
}

// WithJunieMCPOAuth writes the two keys of the `oauth` object that
// junie.jetbrains.com/docs/junie-cli-mcp-configuration.html documents on
// a remote server: `clientId` and `callbackPort`.
func WithJunieMCPOAuth() MCPOption {
	return func(o *mcpOptions) { o.junieOAuth = true }
}

// WithClaudeMCPExtras keeps Claude-only fields out of other targets' MCP configs.
func WithClaudeMCPExtras() MCPOption {
	return func(o *mcpOptions) { o.claudeExtras = true }
}

// WithKiroMCPExtras turns on the four Kiro MCP fields that reached
// `.kiro/settings/mcp.json` by no route before (target-audit
// 2026-08-27, #634). kiro.dev/docs/mcp/configuration/ documents
// `autoApprove` ("Tool names to auto-approve without prompting") and
// `disabledTools` ("Tool names to omit when calling the Agent") on both
// local and remote servers, plus `oauth` ("OAuth configuration for
// servers that require authentication") and `oauthScopes` on remote
// servers only. Scope precedence depends on the client and version;
// use one scopes list (kiro.dev/docs/mcp/configuration/#scopes).
//
// Kiro's `oauth` object is not Claude Code's: it takes clientId,
// clientSecret, redirectUri, clientMetadataUrl, mode, and oauthScopes, where
// Claude Code takes clientId, callbackPort, authServerMetadataUrl, and
// a space-separated scopes string. Each target maps its own documented
// sub-keys, so a spec written for one never leaks an unrecognized key
// into the other's file.
func WithKiroMCPExtras() MCPOption {
	return func(o *mcpOptions) { o.kiroExtras = true }
}

// WithVSCodeMCPExtras enables fields documented by VS Code's MCP reference:
// stdio cwd, envFile, sandboxEnabled, and sandbox; remote oauth; and dev.watch on
// all transports. dev.debug is stdio-only. These fields stay out of other
// schemas, including Copilot CLI's dedicated file and root mirror.
func WithVSCodeMCPExtras() MCPOption {
	return func(o *mcpOptions) { o.vscodeExtras = true }
}

// WriteMCPFile renders mcps with the target schema and writes to path.
// No file is written when mcps is empty or every entry produces an empty
// server block. Adapters call this in lieu of hand-rolling the
// guard / render / write triple at every call site.
func (s *Session) WriteMCPFile(mcps []spec.Entry, schema MCPSchema, path string, dryRun bool, opts ...MCPOption) error {
	if len(mcps) == 0 {
		return nil
	}
	doc, err := s.Notes().MCPDocument(mcps, schema, opts...)
	if err != nil {
		return err
	}
	if doc == "" {
		return nil
	}
	return s.WriteFile(path, doc, dryRun)
}

// MCPDocument renders an MCP server config file from bundle MCP entries.
//
// Each entry's frontmatter accepts: type (stdio|http|sse, default stdio),
// command, args, env, url, headers, description, disabled, roots.
// Empty entries are skipped.
func MCPDocument(mcps []spec.Entry, schema MCPSchema, opts ...MCPOption) (string, error) {
	return (*Notes)(nil).MCPDocument(mcps, schema, opts...)
}

func (notes *Notes) MCPDocument(mcps []spec.Entry, schema MCPSchema, opts ...MCPOption) (string, error) {
	o := mcpOptions{notes: notes}
	for _, opt := range opts {
		opt(&o)
	}
	servers := buildServersMap(mcps, schema, o)
	if len(servers) == 0 {
		return "", nil
	}
	root := map[string]any{}
	switch schema {
	case MCPSchemaVSCodeServers:
		root["servers"] = servers
	default:
		root["mcpServers"] = servers
	}
	raw, err := MarshalJSONIndent(root)
	if err != nil {
		return "", fmt.Errorf("marshal mcp: %w", err)
	}
	return string(raw) + "\n", nil
}

// BuildMCPServersMap renders the same {name: server-config} entries as
// MCPDocument, without the mcpServers/servers wrapper key. For a target
// whose MCP servers live inside a larger, merge-based settings file
// under their own top-level key (augment's `.augment/settings.json`,
// alongside shell, theme, and — once #629 lands — hooks) rather than a
// dedicated MCP-only file WriteMCPFile can overwrite outright. Returns
// nil when mcps is empty or every entry renders empty, so the caller can
// skip setting the key entirely instead of writing an empty map.
func BuildMCPServersMap(mcps []spec.Entry, schema MCPSchema, opts ...MCPOption) map[string]any {
	return (*Notes)(nil).BuildMCPServersMap(mcps, schema, opts...)
}

func (notes *Notes) BuildMCPServersMap(mcps []spec.Entry, schema MCPSchema, opts ...MCPOption) map[string]any {
	o := mcpOptions{notes: notes}
	for _, opt := range opts {
		opt(&o)
	}
	servers := buildServersMap(mcps, schema, o)
	if len(servers) == 0 {
		return nil
	}
	out := make(map[string]any, len(servers))
	for k, v := range servers {
		out[k] = v
	}
	return out
}

// MCPServersBy maps each named server in mcps to what build renders for
// it. A server that renders nothing is left out.
func MCPServersBy(mcps []spec.Entry, build func(spec.Entry) map[string]any) map[string]any {
	out := map[string]any{}
	for _, e := range mcps {
		if e.Name == "" {
			continue
		}
		if entry := build(e); len(entry) > 0 {
			out[e.Name] = entry
		}
	}
	return out
}

func buildServersMap(mcps []spec.Entry, schema MCPSchema, o mcpOptions) map[string]map[string]any {
	servers := map[string]map[string]any{}
	for _, e := range mcps {
		if e.Name == "" {
			continue
		}
		entry := buildServer(e, schema, o)
		if len(entry) == 0 {
			continue
		}
		servers[e.Name] = entry
	}
	return servers
}

// addStdioMCPFields writes the fields of a stdio server to out. vscodeMeta
// is meta with the VS Code overrides applied.
func addStdioMCPFields(out, meta, vscodeMeta map[string]any, o mcpOptions) {
	if cmd := stringField(meta, "command"); cmd != "" {
		out["command"] = cmd
	}
	if args := stringSlice(meta, "args"); len(args) > 0 {
		out["args"] = args
	}
	if cwd := stringField(meta, "cwd"); o.stdioCWD && cwd != "" {
		out["cwd"] = cwd
	}
	// envFile is documented stdio-only by both vendors that gate it:
	// "The envFile option is only available for STDIO servers.
	// Remote servers (HTTP/SSE) do not support envFile."
	// cursor.com/docs/mcp.md. VS Code's own stdio field table lists
	// envFile with no counterpart on the http/sse table. See #692.
	if o.cursorExtras {
		if envFile := stringField(meta, "envFile"); envFile != "" {
			out["envFile"] = envFile
		}
	}
	// cwd, sandboxEnabled, and sandbox are VS Code's own stdio-only
	// fields (target-audit 2026-09-08, #692, #2212); see WithVSCodeMCPExtras.
	if o.vscodeExtras {
		if envFile := stringField(vscodeMeta, "envFile"); envFile != "" {
			out["envFile"] = envFile
		}
		if cwd := stringField(vscodeMeta, "cwd"); cwd != "" {
			out["cwd"] = cwd
		}
		if sandboxEnabled, _ := vscodeMeta["sandboxEnabled"].(bool); sandboxEnabled {
			out["sandboxEnabled"] = true
		}
		if sandbox := buildVSCodeMCPSandbox(vscodeMeta); len(sandbox) > 0 {
			out["sandbox"] = sandbox
		}
	}
}

// addRemoteMCPFields writes the fields of an http, sse or ws server to out,
// apart from its type. vscodeMeta is meta with the VS Code overrides applied.
func addRemoteMCPFields(out, meta, vscodeMeta map[string]any, o mcpOptions) {
	if url := stringField(meta, "url"); url != "" {
		out["url"] = url
	}
	if h := mapField(meta, "headers"); len(h) > 0 {
		out["headers"] = h
	}
	// "Add an auth object to remote server entries that use url":
	// CLIENT_ID / CLIENT_SECRET / scopes, explicit field mapping
	// rather than a generic passthrough so a typo in the spec cannot
	// leak an unrelated key into Cursor's static-OAuth block.
	// cursor.com/docs/mcp.md.
	if o.cursorExtras {
		if auth := buildCursorMCPAuth(meta); len(auth) > 0 {
			out["auth"] = auth
		}
	}
	// headersHelper and the oauth object are remote-only on Claude
	// Code: the ws section says a `ws` entry "accepts the same url,
	// headers, headersHelper, timeout, and alwaysLoad fields as
	// http", and the OAuth flags "only apply to HTTP and SSE
	// transports. They have no effect on stdio servers". See #634.
	if o.claudeExtras {
		if helper := stringField(meta, "headersHelper"); helper != "" {
			out["headersHelper"] = helper
		}
		if oauth := buildClaudeMCPOAuth(meta); len(oauth) > 0 {
			out["oauth"] = oauth
		}
	}
	if o.junieOAuth {
		if oauth := buildJunieMCPOAuth(ResolveMeta(meta, "junie")); len(oauth) > 0 {
			out["oauth"] = oauth
		}
	}
	// VS Code documents oauth on its http/sse table only, with no
	// stdio counterpart. See #692.
	if o.vscodeExtras {
		if oauth := buildVSCodeMCPOAuth(vscodeMeta); len(oauth) > 0 {
			out["oauth"] = oauth
		}
	}
	// Kiro documents oauth and oauthScopes on its remote-server
	// table only; the local-server table has neither. See #634.
	if o.kiroExtras {
		if oauth := buildKiroMCPOAuth(meta); len(oauth) > 0 {
			out["oauth"] = oauth
		}
		if scopes, ok := scopeList(meta, "oauthScopes"); ok {
			out["oauthScopes"] = scopes
		}
	}
}

func buildServer(e spec.Entry, schema MCPSchema, o mcpOptions) map[string]any {
	if o.factoryExtras {
		e.Meta = ResolveMeta(e.Meta, "factory")
	}
	if o.copilotCLIExtras {
		e.Meta = ResolveMeta(e.Meta, "copilot")
	}
	transport := stringField(e.Meta, "type")
	if transport == "" {
		transport = "stdio"
	}
	switch transport {
	case "local":
		transport = "stdio"
	case "streamable-http", "remote":
		transport = "http"
	}
	out := map[string]any{}
	vscodeMeta := e.Meta
	if o.vscodeExtras {
		vscodeMeta = ResolveMeta(e.Meta, "copilot")
	}

	switch transport {
	case "stdio":
		addStdioMCPFields(out, e.Meta, vscodeMeta, o)
	case "http", "sse", "ws":
		addRemoteMCPFields(out, e.Meta, vscodeMeta, o)
		// Remote servers carry an explicit `type` in every schema. A
		// `.mcp.json` entry with only `url` is ambiguous (http vs sse
		// vs ws); stdio stays type-less since it is the inferred
		// default. `ws` takes the same url/headers shape as http per
		// https://code.claude.com/docs/en/mcp, and Qoder documents the
		// same transport. Before it shared this branch, a `ws` entry
		// matched no case at all and was written with no command, no
		// url, and no type: a malformed server object, emitted with no
		// warning. That `url` shape is Claude Code's, not every
		// caller's: a target whose vendor documents no WebSocket
		// transport filters those entries out through
		// DropMCPWebSocket before calling this builder (#855).
		//
		// MCPSchemaServersMapNoType opts out: see its doc comment.
		if schema != MCPSchemaServersMapNoType {
			out["type"] = transport
		}
	}

	if env := mapField(e.Meta, "env"); len(env) > 0 {
		out["env"] = env
	}
	if desc := stringField(e.Meta, "description"); desc != "" {
		out["description"] = desc
	}
	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["disabled"] = true
	}
	if roots := BuildRoots(e.Meta); len(roots) > 0 {
		out["roots"] = roots
	}
	if o.junieTimeout {
		if timeout, ok := IntField(ResolveMeta(e.Meta, "junie"), "timeout"); ok {
			out["timeout"] = timeout
		}
	}
	if o.claudeExtras {
		if timeout, ok := IntField(e.Meta, "timeout"); ok {
			out["timeout"] = timeout
		}
		meta := ResolveMeta(e.Meta, "claude")
		if alwaysLoad, ok := meta["alwaysLoad"].(bool); ok {
			out["alwaysLoad"] = alwaysLoad
		}
		if bareElicitationCapability, ok := meta["bareElicitationCapability"].(bool); ok {
			out["bareElicitationCapability"] = bareElicitationCapability
		}
	}
	// Kiro lists autoApprove and disabledTools in both its local-server
	// and remote-server tables, so both are transport-independent too.
	if o.kiroExtras {
		if approve := stringSlice(e.Meta, "autoApprove"); len(approve) > 0 {
			out["autoApprove"] = approve
		}
		if disabledTools := stringSlice(e.Meta, "disabledTools"); len(disabledTools) > 0 {
			out["disabledTools"] = disabledTools
		}
	}
	if schema == MCPSchemaVSCodeServers {
		out["type"] = transport
	}
	// Cursor's stdio field table marks the discriminant required
	// ("type | Yes | Server connection type | stdio",
	// cursor.com/docs/mcp.md) and every example on that page carries
	// it. Remote transports already got one above. Every other caller
	// of this builder reads a type-less entry as stdio, and Claude Code
	// documents that outright ("Claude Code reads an entry with no type
	// as a stdio server", code.claude.com/docs/en/mcp), so this stays
	// behind the cursor option rather than going schema-wide (#895).
	// Guarded on a non-empty entry so a server that rendered nothing
	// still drops in buildServersMap instead of shipping a lone type.
	if o.cursorExtras && transport == "stdio" && len(out) > 0 {
		out["type"] = transport
	}
	// Copilot CLI documents `tools` on both its local and its http
	// example server, so it is transport-independent. See
	// WithCopilotCLIMCPExtras for why it is not shared with codex.
	if o.copilotCLIExtras {
		if tools := stringSlice(e.Meta, "tools"); len(tools) > 0 {
			out["tools"] = tools
		}
		if timeout, ok := IntField(e.Meta, "timeout"); ok {
			out["timeout"] = timeout
		}
		o.addCopilotMCPEnum(out, e, "deferTools")
		o.addCopilotMCPEnum(out, e, "filterMapping")
		if ms, ok := wholeNumber(e.Meta["slowConnectionThresholdMs"]); ok && ms > 0 && ms <= math.MaxInt32 {
			out["slowConnectionThresholdMs"] = ms
		}
		if v, ok := e.Meta["oidc"].(bool); ok {
			out["oidc"] = v
		}
		switch transport {
		case "stdio":
			if cwd := stringField(e.Meta, "cwd"); cwd != "" {
				out["cwd"] = cwd
			}
			if disable, ok := e.Meta["disableToolCache"].(bool); ok {
				out["disableToolCache"] = disable
			}
		case "http", "sse":
			if clientID := stringField(e.Meta, "oauthClientId"); clientID != "" {
				out["oauthClientId"] = clientID
			}
			if scopes, ok := strictStringSlice(e.Meta, "oauthScopes"); ok {
				out["oauthScopes"] = scopes
			}
			o.addCopilotMCPEnum(out, e, "oauthGrantType")
			if v, ok := e.Meta["oauthPublicClient"].(bool); ok {
				out["oauthPublicClient"] = v
			}
		}
	}
	if o.vscodeExtras && (transport == "stdio" || transport == "http" || transport == "sse") {
		if dev := o.notes.buildVSCodeMCPDev(vscodeMeta, transport == "stdio"); len(dev) > 0 {
			out["dev"] = dev
		}
	}
	if o.factoryExtras {
		addFactoryMCPFields(out, e.Meta, transport)
	}
	return out
}

func (o mcpOptions) addCopilotMCPEnum(out map[string]any, e spec.Entry, key string) {
	allowed := o.copilotCLIEnums[key]
	value, ok := e.Meta[key].(string)
	if !ok || len(allowed) == 0 {
		return
	}
	if slices.Contains(allowed, value) {
		out[key] = value
		return
	}
	o.notes.Project(fmt.Sprintf("copilot: MCP %q %s %q must be one of %s, so no %s is written",
		preview.RedactText(e.Name), key, preview.RedactText(value), strings.Join(allowed, ", "), key))
}

// wholeNumber reads an integer-valued number, rejecting fractions.
func wholeNumber(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			return int64(n), true
		}
	}
	return 0, false
}

// strictStringSlice returns a non-empty list only when every element is a string.
func strictStringSlice(m map[string]any, key string) ([]string, bool) {
	raw, ok := m[key].([]any)
	if !ok || len(raw) == 0 {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// buildClaudeMCPOAuth reads the spec's `oauth` object into the shape
// code.claude.com/docs/en/mcp documents for a `.mcp.json` entry:
// `clientId`, `callbackPort`, `authServerMetadataUrl`, and a
// space-separated `scopes` string. Explicit field mapping, not a
// generic passthrough, so a key meant for another target's
// differently-shaped `oauth` (Kiro's `redirectUri`, Crush's plain bool)
// cannot reach the file.
//
// `clientSecret` is deliberately absent: the vendor says "The client
// secret is stored securely in your system keychain (macOS) or a
// credentials file, not in your config", so writing one here would put
// a secret in a committed file that Claude Code never reads.
func buildClaudeMCPOAuth(meta map[string]any) map[string]any {
	raw, ok := meta["oauth"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if id, _ := raw["clientId"].(string); id != "" {
		out["clientId"] = id
	}
	if port, ok := IntField(raw, "callbackPort"); ok {
		out["callbackPort"] = port
	}
	if url, _ := raw["authServerMetadataUrl"].(string); url != "" {
		out["authServerMetadataUrl"] = url
	}
	if scopes, _ := raw["scopes"].(string); scopes != "" {
		out["scopes"] = scopes
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// buildJunieMCPOAuth copies only the documented Junie keys, so a Claude
// Code key such as `scopes` never reaches `.junie/mcp/mcp.json`.
func buildJunieMCPOAuth(meta map[string]any) map[string]any {
	raw, ok := meta["oauth"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if id, _ := raw["clientId"].(string); id != "" {
		out["clientId"] = id
	}
	if port, ok := IntField(raw, "callbackPort"); ok {
		out["callbackPort"] = port
	}
	return out
}

// buildKiroMCPOAuth reads the spec's `oauth` object into Kiro's own
// documented shape (kiro.dev/docs/mcp/configuration/ "OAuth
// properties"): `clientId`, `clientSecret`, `redirectUri`,
// `clientMetadataUrl`, `mode`, and an `oauthScopes` array. Explicit field
// mapping for the same reason as the Claude Code mapper above.
//
// Unlike Claude Code, Kiro does document `clientSecret` inside the
// config object, with its own warning that "The CLI supports
// confidential clients (clientId + clientSecret)", so it maps here.
func buildKiroMCPOAuth(meta map[string]any) map[string]any {
	raw, ok := meta["oauth"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if id, _ := raw["clientId"].(string); id != "" {
		out["clientId"] = id
	}
	if secret, _ := raw["clientSecret"].(string); secret != "" {
		out["clientSecret"] = secret
	}
	if uri, _ := raw["redirectUri"].(string); uri != "" {
		out["redirectUri"] = uri
	}
	if url, _ := raw["clientMetadataUrl"].(string); url != "" {
		out["clientMetadataUrl"] = url
	}
	if mode := stringField(raw, "mode"); mode != "" {
		out["mode"] = mode
	}
	if scopes, ok := scopeList(raw, "oauthScopes"); ok {
		out["oauthScopes"] = scopes
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// buildVSCodeMCPOAuth reads the spec's `oauth` object into VS Code's
// documented shape (code.visualstudio.com/docs/agents/reference/mcp-configuration):
// `clientId` (required) and `enterpriseManaged` (optional, preview SSO
// flag). Explicit field mapping, not a generic passthrough, for the
// same reason as the Claude Code and Kiro mappers above: VS Code's
// shape has no clientSecret or scopes, so a key meant for another
// target's differently-shaped oauth object never reaches this file.
func buildVSCodeMCPOAuth(meta map[string]any) map[string]any {
	raw, ok := meta["oauth"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if id, _ := raw["clientId"].(string); id != "" {
		out["clientId"] = id
	}
	if em, _ := raw["enterpriseManaged"].(bool); em {
		out["enterpriseManaged"] = true
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// buildVSCodeMCPSandbox reads the spec's `sandbox` object into VS
// Code's per-server shape (code.visualstudio.com/docs/agents/reference/mcp-configuration):
// `filesystem.allowWrite`, `filesystem.denyRead`, `filesystem.denyWrite`,
// `network.allowedDomains`, and `network.deniedDomains`, each a list of
// strings. Explicit mapping, like the oauth mappers, so an unknown key
// never reaches the file.
func buildVSCodeMCPSandbox(meta map[string]any) map[string]any {
	raw, ok := meta["sandbox"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	groups := []struct {
		name string
		keys []string
	}{
		{"filesystem", []string{"allowWrite", "denyRead", "denyWrite"}},
		{"network", []string{"allowedDomains", "deniedDomains"}},
	}
	for _, g := range groups {
		src, ok := raw[g.name].(map[string]any)
		if !ok {
			continue
		}
		group := map[string]any{}
		for _, k := range g.keys {
			if list := stringSlice(src, k); len(list) > 0 {
				group[k] = list
			}
		}
		if len(group) > 0 {
			out[g.name] = group
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// buildVSCodeMCPDev reads the spec's `dev` object into VS Code's
// development-mode shape: `watch` (a glob pattern or array
// of glob patterns) and `debug` (`{type: "node"|"debugpy",
// debugpyPath}`). code.visualstudio.com/docs/agents/reference/mcp-configuration
// ("Development mode") documents watch and debug as the object's only
// two properties, and the linked MCP Dev Guide's Node.js and Python
// examples are the source for debug's own two fields. See #692.
func (notes *Notes) buildVSCodeMCPDev(meta map[string]any, stdio bool) map[string]any {
	raw, ok := meta["dev"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	switch watch := raw["watch"].(type) {
	case string:
		if watch != "" {
			out["watch"] = watch
		}
	case []any:
		if patterns := stringSlice(raw, "watch"); len(patterns) > 0 {
			out["watch"] = patterns
		}
	}
	if stdio {
		if debug := buildVSCodeMCPDevDebug(raw); len(debug) > 0 {
			out["debug"] = debug
		}
	} else if _, present := raw["debug"]; present {
		notes.FieldNoOp("copilot", spec.KindMCP, "dev.debug", 1, "VS Code supports MCP debugging only for stdio servers; dev.watch still applies to remote servers")
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func buildVSCodeMCPDevDebug(dev map[string]any) map[string]any {
	raw, ok := dev["debug"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if t, _ := raw["type"].(string); t != "" {
		out["type"] = t
	}
	if path, _ := raw["debugpyPath"].(string); path != "" {
		out["debugpyPath"] = path
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// scopeList reads a list-valued meta key, reporting presence separately
// from length so an explicitly empty list still emits. Kiro's own doc
// makes `[]` meaningful rather than equivalent to absent: "If you
// encounter OAuth scope errors, use an empty array: `oauthScopes: []`".
func scopeList(m map[string]any, key string) ([]string, bool) {
	raw, ok := m[key].([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out, true
}

// StripMCPDisabled returns mcps with any `disabled: true` meta flag
// removed, and buffers one NoteFieldNoOp report counting how many
// entries carried it. Neither the input slice nor its Meta maps are
// mutated; entries without the flag pass through unchanged (and
// unaliased-but-identical) so callers can share one bundle across
// targets.
//
// Call this before WriteMCPFile for a target whose project-scoped MCP
// file has no working per-server disable key. Writing a dead `disabled:
// true` would let a user believe the server stopped connecting when the
// target ignores the key entirely and keeps using it — worse than
// omitting the field, since the spec now silently lies about the
// server's state. reason is the short, user-facing phrase used in the
// flushed note, e.g. "no file-based way to pre-disable a project-scoped
// MCP server".
func StripMCPDisabled(target string, mcps []spec.Entry, reason string) []spec.Entry {
	return (*Notes)(nil).StripMCPDisabled(target, mcps, reason)
}

func (notes *Notes) StripMCPDisabled(target string, mcps []spec.Entry, reason string) []spec.Entry {
	return notes.stripMCPField(target, mcps, "disabled", reason, func(v any) bool {
		disabled, _ := v.(bool)
		return disabled
	})
}

// StripMCPDescription returns mcps with any `description` meta value
// removed, under the same non-mutating contract and the same
// NoteFieldNoOp report as StripMCPDisabled.
//
// Call this before WriteMCPFile for a target whose MCP schema documents
// no per-server description. The field is pure documentation on the
// spec side, so the note points the author at the key that was dropped
// rather than leaving a vendor-unknown key in a file the tool parses
// against its own field list.
func StripMCPDescription(target string, mcps []spec.Entry, reason string) []spec.Entry {
	return (*Notes)(nil).StripMCPDescription(target, mcps, reason)
}

func (notes *Notes) StripMCPDescription(target string, mcps []spec.Entry, reason string) []spec.Entry {
	return notes.stripMCPField(target, mcps, "description", reason, func(v any) bool {
		desc, _ := v.(string)
		return desc != ""
	})
}

// stripMCPField drops field from every entry whose value for it
// satisfies set, and buffers one NoteFieldNoOp counting them.
func (notes *Notes) stripMCPField(target string, mcps []spec.Entry, field, reason string, set func(any) bool) []spec.Entry {
	out := make([]spec.Entry, len(mcps))
	count := 0
	for i, e := range mcps {
		if !set(e.Meta[field]) {
			out[i] = e
			continue
		}
		count++
		meta := make(map[string]any, len(e.Meta))
		for k, v := range e.Meta {
			if k != field {
				meta[k] = v
			}
		}
		e.Meta = meta
		out[i] = e
	}
	notes.FieldNoOp(target, spec.KindMCP, field, count, reason)
	return out
}

// DropMCPWebSocket returns mcps without its `type: ws` entries and
// buffers one NoteCoverageGap counting the drops. The input slice is
// not mutated.
//
// Call this for a target whose vendor documents no WebSocket transport,
// or documents one the spec's `url` cannot describe. The shared builder
// renders `ws` as `{type, url}` because Claude Code documents that
// exact shape; a target inheriting it from there gets a server entry
// that looks configured and cannot connect, with the transport's one
// documented parameter absent (#809, #855). Dropping the entry with a
// note says so instead. reason is the note's user-facing phrase, e.g.
// "WebSocket transport is not supported; Factory documents only stdio,
// http, and sse".
func DropMCPWebSocket(target string, mcps []spec.Entry, reason string) []spec.Entry {
	return (*Notes)(nil).DropMCPWebSocket(target, mcps, reason)
}

func (notes *Notes) DropMCPWebSocket(target string, mcps []spec.Entry, reason string) []spec.Entry {
	out := make([]spec.Entry, 0, len(mcps))
	dropped := 0
	for _, e := range mcps {
		if transport, _ := e.Meta["type"].(string); transport == "ws" {
			dropped++
			notes.EntryOmitted(target, spec.KindMCP, e.Name)
			continue
		}
		out = append(out, e)
	}
	notes.CoverageGap(target, spec.KindMCP, dropped, reason)
	return out
}

// BuildRoots constructs the `roots` array from spec meta. Each element is
// a map with at least a `uri` key; `name` is optional. Exported so an
// adapter with its own bespoke MCP builder (warp's mcp.go) can render
// the same `roots` shape as this shared builder without duplicating the
// field's parsing.
func BuildRoots(meta map[string]any) []map[string]any {
	raw, _ := meta["roots"].([]any)
	if len(raw) == 0 {
		return nil
	}
	roots := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		m, _ := r.(map[string]any)
		if m == nil {
			continue
		}
		entry := map[string]any{}
		if uri, _ := m["uri"].(string); uri != "" {
			entry["uri"] = uri
		}
		if name, _ := m["name"].(string); name != "" {
			entry["name"] = name
		}
		if len(entry) > 0 {
			roots = append(roots, entry)
		}
	}
	return roots
}

// buildCursorMCPAuth reads the spec's `auth` object into Cursor's static
// OAuth shape: `{CLIENT_ID, CLIENT_SECRET, scopes}`. Explicit field
// mapping, not a generic passthrough, so an unrelated key under `auth`
// (or a value meant for another target's differently-shaped `auth`
// field, e.g. Codex's `auth: "oauth"` string) cannot reach the emitted
// file. Returns nil when the meta value is missing, the wrong type, or
// carries none of the three known keys.
func buildCursorMCPAuth(meta map[string]any) map[string]any {
	raw, ok := meta["auth"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if id, _ := raw["CLIENT_ID"].(string); id != "" {
		out["CLIENT_ID"] = id
	}
	if secret, _ := raw["CLIENT_SECRET"].(string); secret != "" {
		out["CLIENT_SECRET"] = secret
	}
	if scopes := stringSlice(raw, "scopes"); len(scopes) > 0 {
		out["scopes"] = scopes
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func stringSlice(m map[string]any, key string) []string {
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func mapField(m map[string]any, key string) map[string]string {
	raw, ok := m[key].(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

// DropMCPDisabled leaves out every entry marked `disabled: true`, for a
// file where a listed server is live everywhere, such as a user MCP
// file with no per-server disable key. It notes how many it dropped.
func DropMCPDisabled(target string, mcps []spec.Entry, reason string) []spec.Entry {
	return (*Notes)(nil).DropMCPDisabled(target, mcps, reason)
}

func (notes *Notes) DropMCPDisabled(target string, mcps []spec.Entry, reason string) []spec.Entry {
	out := make([]spec.Entry, 0, len(mcps))
	for _, e := range mcps {
		if disabled, _ := e.Meta["disabled"].(bool); disabled {
			notes.EntryOmitted(target, spec.KindMCP, e.Name)
			continue
		}
		out = append(out, e)
	}
	notes.FieldNoOp(target, spec.KindMCP, "disabled", len(mcps)-len(out), reason)
	return out
}
