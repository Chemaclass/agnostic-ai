package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/claudehooks"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/permrule"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	// claudeOverlayFile is the captured non-hooks portion of
	// `.claude/settings.json`. The emitter uses it as the base document
	// when writing settings.json, layering the spec-derived `hooks` key
	// on top.
	claudeOverlayFile = "claude.settings.json"

	// claudeHookOrderFile is a sidecar capturing where `hooks` sat in
	// the source settings.json and the order of its event keys
	// (`PreToolUse`, `PostToolUse`, ...). The claude adapter reads it on
	// emit so the user's authored order survives a round-trip instead of
	// being normalized to the canonical lifecycle order.
	claudeHookOrderFile = "claude.settings.hook-events.json"

	// claudeSettingsSpec is the settings spec a promoted effortLevel lands in.
	claudeSettingsSpec = "claude.yaml"

	// claudePermissionsSpec is the settings spec the imported permission
	// lists land in.
	claudePermissionsSpec = "permissions-claude"
)

// claudeSettingsImport reports what importClaudeSettingsOverlay wrote.
type claudeSettingsImport struct {
	seeded           bool
	effortMoved      bool
	permissionsMoved bool
}

// claudeOverlayDir is an alias for the shared overlay directory.
// Kept as a separate identifier so call sites read claude-scoped.
const claudeOverlayDir = config.AgnosticOverlayDir

// claudeOverlayPath returns the project-relative path to the captured
// Claude settings overlay.
func claudeOverlayPath(root string) string {
	return filepath.Join(root, claudeOverlayDir, claudeOverlayFile)
}

// importClaudeSettingsOverlay writes no overlay when settings.json is
// missing or holds only hooks, so a fresh project gets no empty file.
func importClaudeSettingsOverlay(root, settingsDir string) (claudeSettingsImport, error) {
	return importer{}.importClaudeSettingsOverlay(root, settingsDir)
}

func (im importer) importClaudeSettingsOverlay(root, settingsDir string) (claudeSettingsImport, error) {
	var out claudeSettingsImport
	src := filepath.Join(root, claudeDir, "settings.json")
	data, found, err := im.readNativeJSONBytes(src, false)
	if err != nil || !found {
		return out, err
	}
	doc := adapters.NewOrderedJSON()
	if err := json.Unmarshal(data, doc); err != nil {
		return out, fmt.Errorf("parse %s: %w", src, err)
	}
	removedPolicy, err := im.excludeGeneratedClaudeRejections(root, doc)
	if err != nil {
		return out, err
	}
	if out.effortMoved, err = im.moveClaudeEffortLevel(doc, settingsDir); err != nil {
		return out, err
	}
	if out.permissionsMoved, err = im.moveClaudePermissions(root, doc, settingsDir); err != nil {
		return out, err
	}
	if err := excludeClaudeHookTargetEnv(doc); err != nil {
		return out, err
	}
	if err := im.excludeClaudeCredentials(doc); err != nil {
		return out, err
	}
	if rawHooks, ok := doc.Get("hooks"); ok {
		if err := im.captureClaudeHookOrder(root, doc.Keys(), rawHooks); err != nil {
			return out, err
		}
		doc.Delete("hooks")
	}
	if !removedPolicy && doc.Len() == 0 {
		return out, nil
	}
	indent := adapters.DetectJSONIndent(data)
	raw, err := adapters.MarshalJSONIndentWith(doc, indent)
	if err != nil {
		return out, fmt.Errorf("marshal overlay: %w", err)
	}
	dst := claudeOverlayPath(root)
	if err := im.importMkdirAll(filepath.Dir(dst)); err != nil {
		return out, fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if err := im.importWriteFile(dst, append(raw, '\n'), 0o644); err != nil {
		return out, fmt.Errorf("write %s: %w", dst, err)
	}
	out.seeded = true
	return out, nil
}

// claudePermissionLists are the `permissions` keys a settings spec
// carries. Sibling keys such as defaultMode have no portable form and
// stay in the overlay.
var claudePermissionLists = []string{"allow", "ask", "deny"}

// moveClaudePermissions moves the permission lists out of doc into a
// portable settings spec, so lint and the other targets' coverage notes
// see them. A rule another settings spec or the config already gives
// Claude is dropped instead: sync wrote it into settings.json, and a
// portable copy would widen a rule pinned to Claude to every target.
func (im importer) moveClaudePermissions(root string, doc *adapters.OrderedJSON, settingsDir string) (bool, error) {
	raw, ok := doc.Get("permissions")
	if !ok {
		return false, nil
	}
	perms := adapters.NewOrderedJSON()
	if err := json.Unmarshal(raw, perms); err != nil {
		return false, nil
	}
	owned, err := claudeOwnedPermissionRules(root, settingsDir, im.files)
	if err != nil {
		return false, err
	}
	lists := map[string][]string{}
	for _, list := range claudePermissionLists {
		rawList, ok := perms.Get(list)
		if !ok {
			continue
		}
		var rules []string
		if err := json.Unmarshal(rawList, &rules); err != nil {
			return false, fmt.Errorf("parse Claude settings permissions.%s: %w", list, err)
		}
		for _, rule := range rules {
			if rule == "" || owned[list][rule] {
				continue
			}
			if preview.CredentialInRule(rule) {
				im.output().Keptf("warning: claude: left out a permissions.%s rule in %s: it holds a credential or cannot be checked safely; add it under local/settings by hand; the next sync removes it from that file\n", list, claudeSettingsRelPath())
				continue
			}
			lists[list] = permrule.AppendUnique(lists[list], rule)
		}
		perms.Delete(list)
	}
	n, err := im.writePermissionsSpec(settingsDir, claudePermissionsSpec, lists)
	if err != nil {
		return false, err
	}
	if perms.Len() == 0 {
		doc.Delete("permissions")
	} else if err := doc.Set("permissions", perms); err != nil {
		return false, fmt.Errorf("marshal Claude settings permissions: %w", err)
	}
	return n > 0, nil
}

// claudeOwnedPermissionRules returns, per list, the rules sync already
// writes into settings.json from somewhere other than the spec this
// import owns: other settings specs that reach Claude, portable, protected paths, or under x-claude, and
// outputs.claude.settings.permissions.
func claudeOwnedPermissionRules(root, settingsDir string, files projectfs.Access) (map[string]map[string]bool, error) {
	im := importer{files: files}
	owned := map[string]map[string]bool{}
	add := func(list string, rules []string) {
		for _, rule := range rules {
			if owned[list] == nil {
				owned[list] = map[string]bool{}
			}
			owned[list][rule] = true
		}
	}
	others, err := im.otherSettingsSpecs(settingsDir, filepath.Join(settingsDir, claudePermissionsSpec+".yaml"))
	if err != nil {
		return nil, err
	}
	for _, entry := range others {
		if !entry.EmitsTo("claude") {
			continue
		}
		entry = entry.NativePermissionsFor("claude")
		layers := []any{entry.Meta["permissions"]}
		if hatch, ok := entry.Meta["x-claude"].(map[string]any); ok {
			layers = append(layers, hatch["permissions"])
		}
		for _, layer := range layers {
			perms, _ := layer.(map[string]any)
			for _, list := range claudePermissionLists {
				add(list, jsonvalue.StringSlice(perms[list]))
			}
		}
		groups, _ := spec.ProtectedPaths([]spec.Entry{entry})
		for _, group := range groups {
			for _, path := range group.Paths {
				add(group.Decision, []string{spec.ProtectEditRule(path)})
			}
		}
	}
	for _, name := range adapters.ClaudeOwnedPermissionsFiles {
		path := filepath.Join(root, claudeDir, name)
		lists, found, err := readNativeJSONWithImporter[map[string][]string](im, path, false)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		for list, rules := range lists {
			add(list, rules)
		}
	}
	if cfg, _, err := config.LoadWithAccess(root, files); err == nil &&
		cfg.Outputs["claude"].Settings != nil && cfg.Outputs["claude"].Settings.Permissions != nil {
		p := cfg.Outputs["claude"].Settings.Permissions
		add("allow", p.Allow)
		add("ask", p.Ask)
		add("deny", p.Deny)
	}
	return owned, nil
}

// moveClaudeEffortLevel moves effortLevel out of doc into a settings
// spec whenever a settings spec decides what sync writes for it.
func (im importer) moveClaudeEffortLevel(doc *adapters.OrderedJSON, settingsDir string) (bool, error) {
	raw, ok := doc.Get("effortLevel")
	if !ok {
		return false, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, nil
	}
	plan, level, err := im.planSettingsEffort("claude", value, settingsDir, claudeSettingsSpec)
	if err != nil || plan == effortStays {
		return false, err
	}
	if err := im.writeSettingsSpec(settingsDir, claudeSettingsSpec, settingsEffortSpec(plan, "claude", "effortLevel", level)); err != nil {
		return false, err
	}
	doc.Delete("effortLevel")
	return true, nil
}

// Generated rejections are reconstructed from MCP specs. Capturing them as
// manual overlay policy would resurrect them after a server is re-enabled.
func (im importer) excludeGeneratedClaudeRejections(root string, doc *adapters.OrderedJSON) (bool, error) {
	path := filepath.Join(root, claudeDir, ".agnostic-ai-mcp-disabled.json")
	owned, found, err := readNativeJSONWithImporter[[]string](im, path, false)
	if err != nil || !found {
		return false, err
	}
	const key = "disabledMcpjsonServers"
	raw, ok := doc.Get(key)
	if !ok || len(owned) == 0 {
		return false, nil
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return false, fmt.Errorf("parse Claude settings %s: %w", key, err)
	}
	before := len(names)
	names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(owned, name) })
	if len(names) == 0 {
		doc.Delete(key)
	} else if err := doc.Set(key, names); err != nil {
		return false, fmt.Errorf("marshal Claude settings %s: %w", key, err)
	}
	return len(names) != before, nil
}

// excludeClaudeHookTargetEnv drops the target variable sync writes into
// `env` while command hooks exist. Captured into the overlay, it would
// outlive the last hook.
func excludeClaudeHookTargetEnv(doc *adapters.OrderedJSON) error {
	if err := adapters.SetHookTargetEnv(doc, "claude", false); err != nil {
		return fmt.Errorf("claude settings: %w", err)
	}
	return nil
}

// claudeCredentialHelpers are the settings keys that hold a command
// Claude runs for a credential.
var claudeCredentialHelpers = []string{"apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "otelHeadersHelper"}

// claudeTokenEnv names the env variables Claude Code reads a token or
// passphrase from, whose literal value is a secret whatever its shape,
// such as a Bedrock key the detectors cannot tell apart from a setting.
var claudeTokenEnv = regexp.MustCompile(`^(?:ANTHROPIC_API_KEY|ANTHROPIC_AUTH_TOKEN|CLAUDE_CODE_OAUTH_TOKEN|AWS_BEARER_TOKEN_BEDROCK|AWS_SECRET_ACCESS_KEY|AWS_SESSION_TOKEN|CLAUDE_CODE_CLIENT_KEY_PASSPHRASE)$`)

// claudeHeaderEnv names the env variables that carry request headers. A
// header such as `x-honeycomb-team=...` holds a key under a name no
// detector knows, so any literal value counts.
var claudeHeaderEnv = regexp.MustCompile(`^(?:ANTHROPIC_CUSTOM_HEADERS|OTEL_EXPORTER_OTLP(?:_[A-Z]+)?_HEADERS)$`)

// excludeClaudeCredentials removes each `env` value, helper command, and
// status line command that holds a literal credential, by the rules the
// MCP and user permission imports use, since the overlay is committed
// (#2649). The warning names the key, never the value.
func excludeClaudeCredentials(doc *adapters.OrderedJSON) error {
	return importer{}.excludeClaudeCredentials(doc)
}

func (im importer) excludeClaudeCredentials(doc *adapters.OrderedJSON) error {
	for _, key := range claudeCredentialHelpers {
		raw, ok := doc.Get(key)
		var command string
		if !ok || json.Unmarshal(raw, &command) != nil || !preview.CommandCredentialDetected(command) {
			continue
		}
		doc.Delete(key)
		im.warnClaudeLeftOut(key, "holds a credential")
	}
	if raw, ok := doc.Get("statusLine"); ok {
		var line struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(raw, &line) == nil && preview.CommandCredentialDetected(line.Command) {
			doc.Delete("statusLine")
			im.warnClaudeLeftOut("statusLine", "holds a credential")
		}
	}
	raw, ok := doc.Get("env")
	if !ok {
		return nil
	}
	env := adapters.NewOrderedJSON()
	if json.Unmarshal(raw, env) != nil {
		return nil
	}
	removed := false
	for _, key := range env.Keys() {
		var value string
		rawValue, _ := env.Get(key)
		if json.Unmarshal(rawValue, &value) != nil || value == "" {
			continue
		}
		reason := "holds a credential"
		switch {
		case !literalSettingValue(key, value):
			continue
		case credentialSettingValue(key, value) || claudeTokenEnv.MatchString(key):
		case claudeHeaderEnv.MatchString(key):
			reason = "may hold a credential"
		default:
			continue
		}
		env.Delete(key)
		removed = true
		im.warnClaudeLeftOut("env "+key, reason)
	}
	switch {
	case !removed:
	case env.Len() == 0:
		doc.Delete("env")
	default:
		if err := doc.Set("env", env); err != nil {
			return fmt.Errorf("marshal Claude settings env: %w", err)
		}
	}
	return nil
}

func (im importer) warnClaudeLeftOut(key, reason string) {
	im.output().Keptf("warning: claude: left out %s in %s: it %s, and the next sync removes it from that file; to keep it, set it under x-claude in a settings spec in .agnostic-ai/local/settings\n", key, claudeSettingsRelPath(), reason)
}

func claudeSettingsRelPath() string { return filepath.Join(claudeDir, "settings.json") }

// claudeOverlayRelPath returns the overlay path relative to the project
// root, suitable for printing in import summary lines.
func claudeOverlayRelPath() string {
	return filepath.Join(claudeOverlayDir, claudeOverlayFile)
}

// captureClaudeHookOrder writes the key `hooks` sits next to among
// keys and the event keys of rawHooks, in source order, to
// `.agnostic-ai/overlays/claude.settings.hook-events.json`. The claude
// adapter reads that file on emit, so `hooks` keeps its place and a
// user authored as `PostToolUse` first stays that way across a
// round-trip.
func (im importer) captureClaudeHookOrder(root string, keys []string, rawHooks json.RawMessage) error {
	if len(rawHooks) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(rawHooks))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		// non-object hook value — nothing to record.
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil
	}
	var events []string
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil
		}
		name, _ := key.(string)
		var groups json.RawMessage
		if err := dec.Decode(&groups); err != nil {
			return nil
		}
		if name != "" && !im.guardScope().local.feedsOnlyLocalHooks(name, groups) {
			events = append(events, name)
		}
	}
	if len(events) == 0 {
		return nil
	}
	dst := filepath.Join(root, claudeOverlayDir, claudeHookOrderFile)
	if err := im.importMkdirAll(filepath.Dir(dst)); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	body, err := json.MarshalIndent(claudehooks.OrderOf(keys, events), "", "  ")
	if err != nil {
		return fmt.Errorf("marshal hook order: %w", err)
	}
	if err := im.importWriteFile(dst, append(body, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}
