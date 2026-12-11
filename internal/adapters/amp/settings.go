package amp

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// toolsDisableKey is the one tool key on Amp's settings surface:
// "Disable specific tools by name. Use `builtin:toolname` to disable
// only the built-in tool with that name while allowing an MCP server
// to provide a tool by the same name. Glob patterns using `*` are
// supported" (ampcode.com/docs/cli/settings, and the same sentence in
// ampcode.com/cli-settings.schema.json, which types it as an array of
// strings).
const toolsDisableKey = "amp.tools.disable"

// allowNoKeyReason explains why a portable allow list reaches nothing.
// Amp's schema declares more than twenty properties and not one of them
// admits a tool. The only allow-shaped construct on the whole surface
// is `amp.mcpPermissions`, and it matches MCP *servers* by command or
// url, not tools.
const allowNoKeyReason = "Amp's settings schema has no tool allow-list; amp.tools.disable is its only tool key and it only disables"

// askNoTierReason explains why a portable ask list reaches nothing.
// The vendor states the opposite posture outright: "By default, Amp
// does not ask for approval before running tools"
// (ampcode.com/docs/tools), and its permissions section repeats it
// before pointing at a plugin rather than a setting.
const askNoTierReason = "Amp does not ask for approval before running tools, so its settings have no ask tier; control tool use with a plugin"

// denyNoVocabularyReason explains why a portable deny list reaches
// nothing *yet*. The surface exists and the shape matches, but Amp
// publishes no enumeration of its tool names: "You can see Amp's
// builtin tools by running `amp tools list` in the CLI"
// (ampcode.com/docs/tools). Translating `Bash(rm:*)` into a guessed
// name would write a file Amp silently ignores, which reads as a
// green sync that enforced nothing. The names have to come from a
// real `amp tools list` run before any mapping lands here (#950).
const denyNoVocabularyReason = "Amp publishes its tool names only through `amp tools list`, so a portable rule has no name to translate to; set x-amp with `" + toolsDisableKey + "` in Amp's own spelling"

// modelNoKeyReason explains why a portable model reaches nothing.
// Amp routes models through its model selector
// (ampcode.com/docs/model-selector) and its workspace, not through a
// settings key; no property in cli-settings.schema.json selects one.
const modelNoKeyReason = "no model key in Amp's settings schema; Amp picks models through its model selector"

// workspaceIgnoredKeys are the settings Amp discards when they sit in
// workspace settings: "because anyone who can change a repository could
// otherwise choose them for you" (ampcode.com/docs/cli/settings, fetched
// 2026-12-05). They belong in user or managed settings. Sync still
// writes them, since a later move of the file to user settings needs no
// edit, and says they do nothing here.
var workspaceIgnoredKeys = []string{
	"amp.url",
	"amp.proxy",
	"amp.runner.env.enabled",
	"amp.dangerouslyAllowAll",
	"amp.mcpPermissions",
	"amp.mcpTrustedServers",
	"amp.workspaces",
}

const workspaceIgnoredReason = "Amp ignores it in workspace settings; set it in your user settings or in managed settings"

const (
	DefaultSettingsFile = ".amp/settings.json"
	JSONCSettingsFile   = ".amp/settings.jsonc"
)

// WorkspaceSettingsPath keeps an existing JSONC file active unless the JSON file takes precedence.
func WorkspaceSettingsPath(root string, cfg *config.Config, files projectfs.Access) string {
	if cfg != nil {
		if explicit := emit.OutputMCPFile(cfg, target, ""); explicit != "" {
			return explicit
		}
	}
	_, err := os.Lstat(filepath.Join(root, DefaultSettingsFile))
	if errors.Is(err, fs.ErrNotExist) &&
		projectfs.RegularFileInsideWithAccess(root, filepath.Join(root, JSONCSettingsFile), files) {
		return JSONCSettingsFile
	}
	return DefaultSettingsFile
}

// emitSettingsFile writes (or merges into) the active file Amp finds as "the nearest
// `.amp/settings.json` or `.amp/settings.jsonc`, searched upward from
// your current working directory to the repository root"
// (ampcode.com/docs/cli/settings). MCP servers and settings specs
// share that one file, so they share one merge: two writes to the same
// path in one sync would each rewrite what the other just put there.
//
// Routes through emit.MergeJSONFile so every pre-existing key survives
// the sync. Only `amp.mcpServers` and the keys an author wrote under
// `x-amp` are ever set, and nothing is written at all when neither
// source contributes.
//
// Portable settings fields do not translate here. Amp is deny-only and
// its tool vocabulary is unpublished, so each portable field raises its
// own coverage note instead of a guess; see noteSettingsGaps.
func emitSettingsFile(sess *emit.Session, mcps, settings []spec.Entry, path string, dryRun bool) error {
	noteSettingsGaps(settings, sess.Notes())
	keys := map[string]any{}
	if servers := buildMCPMap(mcps); len(servers) > 0 {
		keys[ampMCPKey] = servers
	}
	// `amp.mcpServers` is excluded from the settings hatch. It is
	// built from MCP specs, each of which already carries its own
	// `x-amp` block for the fields this project does not model, so
	// that is the one route to a server field; a settings spec setting
	// the same key would be a second, half-merged one (#949, #966).
	sess.Notes().MergeSettingsCustomKeys(keys, settings, target, ampMCPKey)
	if len(keys) == 0 {
		return nil
	}
	emit.MergeEntriesOf(keys, ampMCPKey)
	return sess.MergeJSONFile(path, keys, dryRun)
}

// noteSettingsGaps records the portable settings fields that reach
// nothing on Amp, one note per field so each carries its own reason.
// They are different failure modes and collapsing them would hide the
// only one that is temporary: `deny` has a surface waiting for a tool
// vocabulary, while `allow`, `ask`, and `model` have no surface at all.
func noteSettingsGaps(settings []spec.Entry, notes *emit.Notes) {
	allow, deny, ask, model := 0, 0, 0, 0
	for _, entry := range settings {
		if notes.SettingsModel([]spec.Entry{entry}, target) != "" {
			model++
		}
		permissions, _ := entry.Meta["permissions"].(map[string]any)
		if len(emit.StringSlice(permissions["allow"])) > 0 {
			allow++
		}
		if len(emit.StringSlice(permissions["deny"])) > 0 {
			deny++
		}
		if len(emit.StringSlice(permissions["ask"])) > 0 {
			ask++
		}
	}
	notes.FieldNoOp(target, spec.KindSettings, "permissions.allow", allow, allowNoKeyReason)
	notes.FieldNoOp(target, spec.KindSettings, "permissions.deny", deny, denyNoVocabularyReason)
	notes.FieldNoOp(target, spec.KindSettings, "permissions.ask", ask, askNoTierReason)
	notes.FieldNoOp(target, spec.KindSettings, "model", model, modelNoKeyReason)
	for _, key := range workspaceIgnoredKeys {
		count := 0
		for _, entry := range settings {
			if _, ok := emit.SettingsCustomKeys([]spec.Entry{entry}, target, ampMCPKey)[key]; ok {
				count++
			}
		}
		notes.FieldNoOp(target, spec.KindSettings, key, count, workspaceIgnoredReason)
	}
}
