package qoder

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// qoderMCPKey is the settings.json key holding the server map.
const qoderMCPKey = "mcpServers"

// qoderHooksKey is the settings.json key holding the hooks block.
const qoderHooksKey = "hooks"

// mcpWebSocketGapReason explains, in the flushed coverage note, why a
// `type: ws` MCP spec never reaches `.qoder/settings.json`. Qoder does
// document the transport, but on its own terms: the "ws Type (TCP)"
// field table on docs.qoder.com/cli/mcp-reference has exactly two rows,
// `tcp` ("TCP connection parameters (host/port)") and `type` ("ws").
// `url` belongs to the `sse` and `http` tables only, and the spec has
// no field carrying a host and port, so a `{"type": "ws", "url": ...}`
// entry would name the one transport whose documented parameter it
// cannot supply (target-audit 2026-09-18, #855).
const mcpWebSocketGapReason = "WebSocket transport is not supported; Qoder's ws entries take a tcp host/port object, which the spec has no field for"

// emitSettings merges the `mcpServers` map and the `hooks` block into
// `.qoder/settings.json` (default; override via outputs.qoder.mcp-file)
// in one write. Routes through MergeJSONFile so the rest of that file
// (the `mcp` group's `enableAllProjectMcpServers` /
// `enabledProjectMcpServers` and custom model fields) survives a sync.
// Portable settings own `model.name` and the allow, deny, and ask lists;
// native sibling fields within both objects are preserved.
//
// That file is JSONC: "Configuration files are in JSON format
// (supporting // comments, see below)" and "Configuration files can
// contain comments (ignored during parsing), making it easy to add
// explanations for team conventions" (docs.qoder.com/cli/settings).
// `encoding/json` rejects a `//` comment, so MergeJSONFile strips JSONC
// before parsing. Keys survive; comments do not, since the document is
// re-rendered from parsed values, and the sync that drops them says so
// (target-audit 2026-09-11, #725).
//
// Both keys merge in the same MergeJSONFile call rather than two
// separate ones. MergeJSONFile reads the on-disk file fresh on every
// call, and during sync's collision-detection capture pass writes
// never reach disk, so a second call would read the same pre-write
// file and produce a second, divergent snapshot for the same path from
// the same target: one carrying only `mcpServers`, the other only
// `hooks`. That trips the collision check as though two different
// targets disagreed on the file's content, when only qoder writes it
// (#629).
//
// No file is written when MCP, hook, and settings inputs all render empty.
func emitSettings(sess *emit.Session, cfg *config.Config, mcps, hooks, settings []spec.Entry, path string, dryRun bool) error {
	if preserved, err := sess.PreserveHandoffConfig(cfg, path, settingsKinds, target, emit.HandoffGrantFormat{}); preserved || err != nil {
		return err
	}
	keys := map[string]any{}
	mcps = sess.Notes().DropMCPWebSocket(target, mcps, mcpWebSocketGapReason)
	if servers := buildMCPMap(mcps); len(servers) > 0 {
		keys[qoderMCPKey] = servers
	}
	if block := buildHooksBlockWithSession(sess, hooks, sess.Notes()); block != nil {
		keys[qoderHooksKey] = block
	}
	if model := sess.Notes().SettingsModel(settings, target); model != "" {
		keys["model"] = map[string]any{"name": model}
	}
	if permissions := emit.SettingsPermissions(settings); permissions != nil {
		keys["permissions"] = permissions
	}
	// An `x-qoder` block on a settings spec carries the keys this
	// adapter does not model, the `mcp` group's own flags among them,
	// straight into the same write (#949). It merges with the managed
	// keys above rather than replacing them, so an author's
	// `x-qoder.permissions.deny` entry joins the translated deny list
	// (#966).
	//
	// `mcpServers` is excluded from that merge and unioned by server
	// name instead. A server definition is one record: merging inside
	// one put the hatch's `command` beside the spec's `args`, and a
	// `url` beside a `command` (#974).
	sess.Notes().MergeSettingsCustomKeys(keys, settings, target, qoderMCPKey)
	sess.Notes().MergeSettingsCustomRecordMap(keys, settings, target, qoderMCPKey)
	grantOnly, err := mergeAdditionalDirectories(sess, keys, cfg, path, dryRun)
	if err != nil {
		return err
	}
	// Hook entries sync did not write stay; sync claims only its own,
	// x-qoder hooks included, once they joined the block (#1858).
	value, ok, err := sess.OwnedEventLists(path, qoderHooksKey, keys[qoderHooksKey], dryRun)
	if err != nil {
		return fmt.Errorf("qoder hooks: %w", err)
	}
	if ok {
		keys[qoderHooksKey] = value
	} else {
		delete(keys, qoderHooksKey)
	}
	// A file that would only lose the grant is not written, so the
	// release of the earlier output takes out only what sync added.
	if len(keys) == 0 || grantOnly && len(keys) == 1 {
		return nil
	}
	if err := sess.MaterializeNeutralHookScripts(hooks, target, emit.HookScriptsDir(target), dryRun); err != nil {
		return err
	}
	emit.MergeEntriesOf(keys, qoderMCPKey)
	return sess.MergeJSONFileNested(path, keys, []string{"model", "permissions", qoderHooksKey}, dryRun)
}

func buildMCPMap(mcps []spec.Entry) map[string]any {
	return emit.MCPServersBy(mcps, buildMCPServer)
}

// buildMCPServer renders one `mcpServers.<name>` entry from the field
// set docs.qoder.com/cli/mcp-reference publishes. The stdio table adds
// `cwd` ("/path/to/dir" in the vendor's own example) on top of
// `command`/`args`/`env`; the http and sse tables carry `url` plus
// `headers` and an explicit `type`. A fourth table, "ws Type (TCP)",
// carries `tcp` and `type` and no `url` at all, so emitSettings drops
// those entries before they reach here (see mcpWebSocketGapReason).
// The page's "Common Optional Fields"
// table then adds nine more, every one of which reached the emitted
// file by no route before #641: `timeout` ("Connection/request timeout
// (in milliseconds)"), `description` ("Server description, displayed in
// the management view"), `trust` ("Trusts the server, skipping
// confirmation when its tools are called"), `includeTools` ("Registers
// only the listed tools"), `excludeTools` ("Excludes the listed
// tools"), `disabled` ("Disables the server (keeps the configuration
// without deleting it)"), `alwaysAllow` ("List of tool names that are
// always allowed without confirmation"), and `oauth` ("OAuth
// authorization configuration").
//
// `oauth` passes through as whatever object the spec declares, unlike
// the claude and kiro mappers in the shared builder. The vendor's own
// description is open-ended, "fields include enabled, clientId,
// clientSecret, authorizationUrl, tokenUrl, scopes, callbackPort,
// etc.", so there is no closed list to map against and no
// `additionalProperties: false` to punish a key outside it.
func buildMCPServer(e spec.Entry) map[string]any {
	transport, _ := e.Meta["type"].(string)
	if transport == "" {
		transport = "stdio"
	}
	out := map[string]any{}

	switch transport {
	case "http", "sse", "streamable-http":
		url, _ := e.Meta["url"].(string)
		if url == "" {
			return nil
		}
		out["type"] = transport
		out["url"] = url
		if h := emit.StringMap(e.Meta["headers"]); len(h) > 0 {
			out["headers"] = h
		}
	default: // stdio, Qoder's own documented default
		cmd, _ := e.Meta["command"].(string)
		if cmd == "" {
			return nil
		}
		out["command"] = cmd
		if args := emit.StringSlice(e.Meta["args"]); len(args) > 0 {
			out["args"] = args
		}
		if cwd, _ := e.Meta["cwd"].(string); cwd != "" {
			out["cwd"] = cwd
		}
	}

	if env := emit.StringMap(e.Meta["env"]); len(env) > 0 {
		out["env"] = env
	}
	if desc, _ := e.Meta["description"].(string); desc != "" {
		out["description"] = desc
	}
	if timeout, ok := emit.IntField(e.Meta, "timeout"); ok {
		out["timeout"] = timeout
	}
	if trust, _ := e.Meta["trust"].(bool); trust {
		out["trust"] = true
	}
	if include := emit.StringSlice(e.Meta["includeTools"]); len(include) > 0 {
		out["includeTools"] = include
	}
	if exclude := emit.StringSlice(e.Meta["excludeTools"]); len(exclude) > 0 {
		out["excludeTools"] = exclude
	}
	if allow := emit.StringSlice(e.Meta["alwaysAllow"]); len(allow) > 0 {
		out["alwaysAllow"] = allow
	}
	if disabled, _ := e.Meta["disabled"].(bool); disabled {
		out["disabled"] = true
	}
	if oauth, ok := e.Meta["oauth"].(map[string]any); ok && len(oauth) > 0 {
		out["oauth"] = oauth
	}

	// Older imports wrote the revision and the gateway URL at the top
	// level. An x-qoder value wins over either.
	for _, key := range []string{"protocolVersion", "qoder_url"} {
		if legacy, ok := e.Meta[key].(string); ok {
			native, _ := e.Meta["x-qoder"].(map[string]any)
			if _, overridden := native[key]; !overridden {
				out[key] = legacy
			}
		}
	}
	var keys []string
	emit.MergeCustomTargetMeta(out, &keys, e.Meta, target, mcpBuiltKeys...)

	return out
}

// UserMCPServers renders mcps as the `mcpServers` map of the user
// settings file, with the builder the project file uses.
func (Adapter) UserMCPServers(mcps []spec.Entry, collectors ...*emit.Notes) map[string]any {
	notes := emit.FirstNotes(collectors)
	return buildMCPMap(notes.DropMCPWebSocket(target, mcps, mcpWebSocketGapReason))
}

// mcpBuiltKeys are the server keys the MCP builder writes itself, so an
// `x-qoder` value never overrides them.
var mcpBuiltKeys = []string{
	"type", "url", "headers", "command", "args", "cwd", "env",
	"description", "timeout", "trust", "includeTools", "excludeTools",
	"alwaysAllow", "disabled", "oauth",
}

// MCPLaunchView reports the `url` and `args` values the MCP builder
// copies from `x-<target>` as written.
func (Adapter) MCPLaunchView() emit.MCPLaunchView {
	return emit.MCPLaunchView{Passthrough: emit.LaunchPassthrough(mcpBuiltKeys...)}
}

// settingsKinds are the gitignore.commit kinds that write the settings
// file. Only they keep the repo store's absolute path out of it.
var settingsKinds = []string{"settings", "mcps", "hooks"}

// RepoMemoryFiles names the settings file, whose
// permissions.additionalDirectories holds the repo store of personal
// memory once memory.personal is repo.
func (Adapter) RepoMemoryFiles(cfg *config.Config) []string {
	path := emit.OutputMCPFile(cfg, target, defaultMCPFile)
	if !emit.RepoMemoryFile(cfg, path, settingsKinds, target) && !emit.HandoffConfigFile(cfg, path, settingsKinds, target) {
		return nil
	}
	return []string{path}
}

// mergeAdditionalDirectories owns permissions.additionalDirectories item by
// item, so the user's own entries and any other list in the same file stay
// across syncs. It adds the repo store of personal memory when that store
// lies outside the checkout, so Qoder approves the saves there instead of
// sending them to its classifier, and removes it again once it no longer
// does. It reports whether the only change it planned was taking out
// sync's own entries from a file with no other managed keys.
func mergeAdditionalDirectories(sess *emit.Session, keys map[string]any, cfg *config.Config, path string, dryRun bool) (bool, error) {
	permissions, _ := keys["permissions"].(map[string]any)
	planned, _ := permissions["additionalDirectories"].([]any)
	existing, _ := sess.ExistingJSONObject(path, "permissions", dryRun)["additionalDirectories"].([]any)
	if cfg != nil && slices.Contains(cfg.Builtins, emit.MemoryBuiltin) && emit.PersonalMemoryLeavesCheckoutIn(cfg, path, settingsKinds, target) {
		dir, err := sess.PersonalMemoryDirForIn(cfg, path, settingsKinds, target)
		if err != nil {
			return false, err
		}
		if err := sess.CreateRepoMemoryStore(cfg, dir, dryRun); err != nil {
			return false, err
		}
		// A folder the user listed first stays theirs.
		store := sess.WithoutUserItems(path, []string{"permissions", "additionalDirectories"}, existing, []any{filepath.ToSlash(dir)})
		if len(store) > 0 && !slices.Contains(planned, store[0]) {
			planned = append(planned, store[0])
		}
	}
	dir, err := sess.HandoffAccessRoot(cfg, path, settingsKinds, target, "permissions.additionalDirectories", emit.HandoffGrantFormat{}, dryRun)
	if err != nil {
		return false, err
	}
	if dir != "" {
		store := sess.WithoutUserItems(path, []string{"permissions", "additionalDirectories"}, existing, []any{dir})
		if len(store) > 0 && !slices.Contains(planned, store[0]) {
			planned = append(planned, store[0])
		}
	}
	if len(planned) == 0 && len(sess.PriorClaimedItems(path, []string{"permissions", "additionalDirectories"})) == 0 {
		return false, nil
	}
	if len(planned) == 0 && len(existing) == 0 {
		return false, nil
	}
	grantOnly := len(planned) == 0 && permissions == nil
	merged, claims := sess.MergeOwnedLists(path, []string{"permissions"},
		map[string][]any{"additionalDirectories": existing},
		map[string][]any{"additionalDirectories": planned})
	if permissions == nil {
		permissions = map[string]any{}
		keys["permissions"] = permissions
	}
	list := merged["additionalDirectories"]
	if len(list) == 0 {
		permissions["additionalDirectories"] = emit.RemoveJSONKey
		return grantOnly, nil
	}
	// With no entry of its own left, sync releases its earlier claim, so a
	// directory the user adds by hand later is not taken out again.
	if len(claims["additionalDirectories"]) == 0 {
		permissions["additionalDirectories"] = emit.CarriedJSONValue(list)
		return grantOnly, nil
	}
	permissions["additionalDirectories"] = emit.ClaimedJSONItems(list, claims["additionalDirectories"])
	return false, nil
}
