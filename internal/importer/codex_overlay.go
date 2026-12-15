package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const (
	// codexOverlayFile is the captured non-hooks/non-mcp-servers portion
	// of `.codex/config.toml`. The emitter loads it and concatenates it
	// before the spec-derived hooks + mcp_servers sections so a re-sync
	// from a fresh checkout still produces a config.toml with model,
	// sandbox, profiles, model_providers, history, notify, and any
	// other top-level keys the user had configured.
	codexOverlayFile = "codex.config.toml"

	// codexSettingsSpec is the settings spec a promoted
	// model_reasoning_effort lands in.
	codexSettingsSpec = "codex.yaml"
)

// codexOverlayDir is an alias for the shared overlay directory. Kept
// as a separate identifier so call sites read codex-scoped.
const codexOverlayDir = config.AgnosticOverlayDir

// codexOverlayPath returns the project-relative path to the captured
// Codex config overlay.
func codexOverlayPath(root string) string {
	return filepath.Join(root, codexOverlayDir, codexOverlayFile)
}

// codexOverlayRelPath returns the overlay path relative to the project
// root, suitable for printing in import summary lines.
func codexOverlayRelPath() string {
	return filepath.Join(codexOverlayDir, codexOverlayFile)
}

// importCodexConfigOverlay reads `.codex/config.toml` under root, drops
// the `hooks` and `mcp_servers` keys (the spec-derived sections), and
// writes the remainder to `.agnostic-ai/overlays/codex.config.toml`.
//
// The overlay file becomes the authoritative source of every other
// `.codex/config.toml` key the user has configured (`model`, `sandbox`,
// `approval_policy`, `notify`, `[history]`, `[profiles.*]`,
// `[model_providers.*]`, and any future Codex keys). On `sync -t codex`
// the adapter prepends the overlay body before the generated hooks +
// MCP sections. Without the overlay, a wipe of `.codex/` between
// import and sync would destroy every non-managed key.
//
// A promotable top-level `model_reasoning_effort` moves to the portable
// settings `effort` in settingsDir instead, so every target syncs it;
// promoted reports that.
//
// Sync writes the repo memory store and the shared handoff store into
// `sandbox_workspace_write.writable_roots`; each names one machine, so the
// overlay leaves them out and sync adds them again. Roots the user wrote
// stay.
//
// Returns (false, nil) when config.toml is missing or contains only
// `hooks` and/or `mcp_servers`, so a fresh project does not get a
// surprise empty overlay file. Returns (true, nil) when the overlay
// was actually written.
func (im Importer) importCodexConfigOverlay(root, settingsDir string, syncRoots adapters.GrantedRoots) (seeded, promoted bool, err error) {
	src := filepath.Join(root, CodexConfigTOML)
	data, err := im.readRegular(src)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("read %s: %w", src, err)
	}

	// Validate that the input is parseable as TOML before trying to strip
	// the spec-managed sections; surfacing a parse error here points the
	// user at the real config.toml rather than the filtered overlay.
	raw := header.Strip(string(data))
	doc := map[string]any{}
	if _, err := toml.Decode(raw, &doc); err != nil {
		return false, false, fmt.Errorf("parse %s: %w", src, err)
	}
	delete(doc, "hooks")
	delete(doc, "mcp_servers")
	raw, dropped, err := im.dropSyncWritableRoots(raw, doc, syncRoots)
	if err != nil {
		return false, false, err
	}
	raw, ownModel, err := im.dropAliasedCodexModel(root, raw, doc, settingsDir)
	if err != nil {
		return false, false, err
	}
	if raw, promoted, err = im.promoteCodexEffort(raw, doc, settingsDir, ownModel); err != nil {
		return false, false, err
	}
	if len(doc) == 0 {
		if dropped {
			return false, promoted, im.emptyCodexOverlay(root)
		}
		return false, promoted, nil
	}

	// Text-level strip preserves multi-line string literals, comments,
	// blank lines, and key ordering that a decode/encode round-trip
	// would otherwise normalize away. Falling back to encoding via the
	// TOML library only happens when the text strip cannot produce a
	// valid overlay (e.g. malformed input the parser still accepted).
	filtered := stripCodexSpecManagedSections(raw)
	if filtered = strings.TrimSpace(filtered); filtered != "" {
		filtered += "\n"
	}
	if filtered == "" {
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).Encode(doc); err != nil {
			return false, promoted, fmt.Errorf("encode overlay: %w", err)
		}
		filtered = buf.String()
	}

	if filtered, err = im.withoutCodexCredentials(filtered); err != nil {
		return false, promoted, err
	}
	dst := codexOverlayPath(root)
	if strings.TrimSpace(filtered) == "" {
		if _, err := os.Stat(dst); err == nil {
			if err := im.ImportWriteFile(dst, nil, 0o644); err != nil {
				return false, promoted, fmt.Errorf("write %s: %w", dst, err)
			}
		}
		return false, promoted, nil
	}
	if err := im.ImportMkdirAll(filepath.Dir(dst)); err != nil {
		return false, promoted, fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if err := im.ImportWriteFile(dst, []byte(filtered), 0o644); err != nil {
		return false, promoted, fmt.Errorf("write %s: %w", dst, err)
	}
	return true, promoted, nil
}

// withoutCodexCredentials removes from text, an overlay, each value that
// holds a literal credential, by the checks the MCP import uses, since the
// overlay is committed (#2669). A key under an `env_` name holds variable
// names, not values. Text with no credential comes back as written;
// otherwise it is encoded again and loses its comments and layout.
func (im Importer) withoutCodexCredentials(text string) (string, error) {
	doc := map[string]any{}
	if _, err := toml.Decode(text, &doc); err != nil {
		return text, fmt.Errorf("parse overlay: %w", err)
	}
	paths := codexCredentialPaths(doc)
	if len(paths) == 0 {
		return text, nil
	}
	for _, path := range paths {
		deleteCodexPath(doc, path)
		im.output().Keptf("warning: codex: left out %s in %s: it holds a credential, and the next sync removes it from that file; keep it in ~/.codex/config.toml\n", strings.Join(path, "."), CodexConfigTOML)
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(doc); err != nil {
		return text, fmt.Errorf("encode overlay: %w", err)
	}
	im.output().Keptf("note: %s lost its comments and layout in the overlay, which import wrote again without those values\n", CodexConfigTOML)
	return buf.String(), nil
}

// codexProseKeys hold instructions, where a URL or a `Name: value` line
// is prose, so only a token by its prefix counts there.
var codexProseKeys = map[string]bool{"instructions": true, "developer_instructions": true, "compact_prompt": true}

// codexCredentialPaths returns the path of each value in table that holds
// a credential. A list counts as one value, since the overlay can only
// leave it out whole. Under a key that starts with `env_`, values are
// variable names, so only a credential by its shape counts.
func codexCredentialPaths(table map[string]any) [][]string {
	_, hidden := preview.RedactTree(table, nil, func(path []any, value any) bool {
		key, names := "", false
		for _, step := range path {
			if name, ok := step.(string); ok {
				key, names = name, names || strings.HasPrefix(name, "env_")
			}
		}
		return codexCredentialIn(key, value, names)
	})
	var paths [][]string
	for _, path := range hidden {
		var keys []string
		for _, step := range path {
			name, ok := step.(string)
			if !ok {
				break
			}
			keys = append(keys, name)
		}
		if n := len(paths); n == 0 || !slices.Equal(paths[n-1], keys) {
			paths = append(paths, keys)
		}
	}
	return paths
}

// codexCredentialIn reports whether value, under key, holds a credential
// by itself. A string list is also read as one command, as `notify` is;
// codexCredentialPaths checks each item.
func codexCredentialIn(key string, value any, names bool) bool {
	switch value := value.(type) {
	case string:
		switch {
		case !literalSettingValue(key, value):
			return false
		case names:
			return preview.CredentialDetected(value)
		case codexProseKeys[key]:
			return preview.TokenIn(value)
		}
		return credentialSettingValue(key, value)
	case []any:
		var words []string
		for _, item := range value {
			if word, ok := item.(string); ok {
				words = append(words, word)
			}
		}
		return len(words) > 0 && preview.CommandCredentialDetected(adapters.ExecFormCommand(words[0], words[1:]))
	}
	return false
}

// withoutOverlayCredentials removes credentials from the Claude or Codex
// overlay at path, which an import restores as an earlier import wrote it
// when the tool file still matches the last sync.
func (im Importer) withoutOverlayCredentials(path string, data []byte, root string) ([]byte, error) {
	if len(data) == 0 {
		return data, nil
	}
	switch filepath.Clean(path) {
	case filepath.Clean(codexOverlayPath(root)):
		text, err := im.withoutCodexCredentials(string(data))
		if err != nil || text == string(data) {
			return data, err
		}
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		return []byte(text), nil
	case filepath.Clean(ClaudeOverlayPath(root)):
		return im.withoutClaudeOverlayCredentials(data)
	}
	return data, nil
}

func (im Importer) withoutClaudeOverlayCredentials(data []byte) ([]byte, error) {
	doc := adapters.NewOrderedJSON()
	if json.Unmarshal(data, doc) != nil {
		return data, nil
	}
	indent := adapters.DetectJSONIndent(data)
	before, err := adapters.MarshalJSONIndentWith(doc, indent)
	if err != nil {
		return data, nil
	}
	if err := im.excludeClaudeCredentials(doc); err != nil {
		return data, err
	}
	after, err := adapters.MarshalJSONIndentWith(doc, indent)
	if err != nil {
		return data, fmt.Errorf("marshal overlay: %w", err)
	}
	if bytes.Equal(before, after) {
		return data, nil
	}
	return append(after, '\n'), nil
}

// deleteCodexPath removes the value at path and each table it leaves
// empty.
func deleteCodexPath(table map[string]any, path []string) {
	if len(path) == 1 {
		delete(table, path[0])
		return
	}
	child, ok := table[path[0]].(map[string]any)
	if !ok {
		return
	}
	deleteCodexPath(child, path[1:])
	if len(child) == 0 {
		delete(table, path[0])
	}
}

// emptyCodexOverlay empties an overlay a past import filled with roots sync
// grants, which nothing else of config.toml remains to replace.
func (im Importer) emptyCodexOverlay(root string) error {
	dst := codexOverlayPath(root)
	if _, err := os.Stat(dst); err != nil {
		return nil
	}
	if err := im.ImportWriteFile(dst, nil, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	im.output().Keptf("note: %s held only roots sync grants, so it is now empty; delete it\n", codexOverlayRelPath())
	return nil
}

// dropSyncWritableRoots removes the roots sync grants from the sandbox
// table of doc and from raw. It edits raw in place when it can, and
// otherwise encodes doc, which loses comments but never a root.
func (im Importer) dropSyncWritableRoots(raw string, doc map[string]any, granted adapters.GrantedRoots) (string, bool, error) {
	table, _ := doc["sandbox_workspace_write"].(map[string]any)
	held, _ := table["writable_roots"].([]any)
	var kept []any
	for _, root := range held {
		if name, ok := root.(string); !ok || !granted.Has(name) {
			kept = append(kept, root)
		}
	}
	if len(kept) == len(held) {
		return raw, false, nil
	}
	if len(kept) == 0 {
		delete(table, "writable_roots")
		if len(table) == 0 {
			delete(doc, "sandbox_workspace_write")
		}
	} else {
		table["writable_roots"] = kept
	}
	if edited, lost, ok := codex.RemoveWritableRoots(raw, granted.Has); ok {
		if lost {
			im.output().Keptf("note: %s lists sandbox roots with comments on lines import shares, so the overlay lost those comments\n", CodexConfigTOML)
		}
		return edited, true, nil
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(doc); err != nil {
		return raw, false, fmt.Errorf("encode overlay: %w", err)
	}
	im.output().Keptf("note: %s keeps its sandbox roots in a form import does not edit, so the overlay lost its comments and layout\n", CodexConfigTOML)
	return buf.String(), true, nil
}

// promoteCodexEffort moves a top-level model_reasoning_effort out of raw
// and doc into the portable settings `effort`. A value another settings
// spec shadows stays, since the overlay outranks portable settings. The
// text edit is kept only when raw still decodes to doc without the key,
// so an unusual layout stays in the overlay untouched. model, when set,
// is the key and value of the `model` entry of the settings spec it
// rewrites, which stays there as written.
func (im Importer) promoteCodexEffort(raw string, doc map[string]any, settingsDir string, model []*yaml.Node) (string, bool, error) {
	const key = "model_reasoning_effort"
	plan, level, err := im.planSettingsEffort("codex", doc[key], settingsDir, codexSettingsSpec)
	if err != nil {
		return raw, false, err
	}
	if plan == effortGiven {
		return im.dropGivenCodexEffort(raw, doc, settingsDir, level)
	}
	if plan != effortPromote {
		return raw, false, nil
	}
	stripped, ok := withoutTopLevelTOMLKey(raw, doc, key)
	if !ok {
		return raw, false, nil
	}
	var effort yaml.Node
	if err := effort.Encode(settingsEffortSpec(plan, "codex", key, level)); err != nil {
		return raw, false, fmt.Errorf("marshal settings %s: %w", codexSettingsSpec, err)
	}
	written := &yaml.Node{Kind: yaml.MappingNode, Content: append(slices.Clone(model), effort.Content...)}
	var settings bytes.Buffer
	enc := yaml.NewEncoder(&settings)
	enc.SetIndent(2)
	if err := enc.Encode(written); err != nil {
		return raw, false, fmt.Errorf("marshal settings %s: %w", codexSettingsSpec, err)
	}
	if err := enc.Close(); err != nil {
		return raw, false, fmt.Errorf("marshal settings %s: %w", codexSettingsSpec, err)
	}
	if err := im.writeSettingsBytes(settingsDir, codexSettingsSpec, settings.Bytes()); err != nil {
		return raw, false, err
	}
	delete(doc, key)
	return stripped, true, nil
}

// dropGivenCodexEffort removes model_reasoning_effort from raw and doc
// when the settings specs already give Codex level. codex.yaml stays as
// written; when it pins level, the effort a model tier would give, a
// note says how to follow the tier again.
func (im Importer) dropGivenCodexEffort(raw string, doc map[string]any, settingsDir, level string) (string, bool, error) {
	const key = "model_reasoning_effort"
	if stripped, ok := withoutTopLevelTOMLKey(raw, doc, key); ok {
		raw = stripped
		delete(doc, key)
	}
	own := filepath.Join(settingsDir, codexSettingsSpec)
	pinned := im.settingsSpecEntry(own, "effort")
	if pinned == nil || pinned[1].Kind != yaml.ScalarNode || pinned[1].Value != level {
		return raw, false, nil
	}
	specs, err := im.otherSettingsSpecsFor("codex", settingsDir, "")
	if err != nil {
		return raw, false, err
	}
	for i, entry := range specs {
		if entry.Path == own {
			specs[i].Meta = maps.Clone(entry.Meta)
			delete(specs[i].Meta, "effort")
		}
	}
	if effort, tier := im.settingsEffort(specs, "codex"); tier != "" && effort == level {
		im.output().Keptf("note: %s sets effort: %s, the effort of model tier %s; delete that line so sync follows %s\n", im.codexSettingsSpecRelPath(), level, tier, tier)
	}
	return raw, false, nil
}

// codexSettingsSpecRelPath is codex.yaml relative to the project root.
func (im Importer) codexSettingsSpecRelPath() string {
	dir := config.SourceBaseDir + "/settings"
	if cfg := im.SourceScope().Config; cfg != nil && cfg.Sources.Settings != "" {
		dir = cfg.Sources.Settings
	}
	return filepath.Join(dir, codexSettingsSpec)
}

// dropAliasedCodexModel removes a top-level `model` from raw and doc when
// the settings specs give Codex a vendor alias that names that id. Kept,
// the overlay would outrank the alias and pin the id. An overlay that
// already holds a `model` line keeps it, since a user may pin one on
// purpose, and import writes the native id into it as before; when that
// id is one of the alias, a note says how to follow the alias again.
// ownModel is the `model` entry of codex.yaml, which promoteCodexEffort
// rewrites, once the overlay no longer carries the model.
func (im Importer) dropAliasedCodexModel(root, raw string, doc map[string]any, settingsDir string) (string, []*yaml.Node, error) {
	const key = "model"
	model, _ := doc[key].(string)
	if model == "" {
		return raw, nil, nil
	}
	settings, err := im.otherSettingsSpecsFor("codex", settingsDir, "")
	if err != nil {
		return raw, nil, err
	}
	alias := settingsModelAlias(settings, im.configTiers(), "codex")
	if im.codexOverlayHoldsModel(root) {
		if adapters.ModelAliasNames("codex", alias, model) {
			im.output().Keptf("note: %s pins model = %q, an id of the settings alias %s; delete that line so sync follows %s\n", codexOverlayRelPath(), model, alias, alias)
		}
		return raw, nil, nil
	}
	if !im.aliasNamesModel("codex", alias, model) {
		return raw, nil, nil
	}
	stripped, ok := withoutTopLevelTOMLKey(raw, doc, key)
	if !ok {
		return raw, nil, nil
	}
	delete(doc, key)
	return stripped, im.settingsSpecEntry(filepath.Join(settingsDir, codexSettingsSpec), key), nil
}

// settingsSpecEntry is the key and value nodes of key in the settings
// spec at path, as written, or nil when it has none.
func (im Importer) settingsSpecEntry(path, key string) []*yaml.Node {
	data, err := im.readRegular(path)
	if err != nil {
		return nil
	}
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil {
		return nil
	}
	mapping := topMapping(&doc)
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	if at := textedit.MappingIndex(mapping, key); at >= 0 {
		return mapping.Content[at : at+2]
	}
	return nil
}

// codexOverlayHoldsModel reports whether the overlay under root sets a
// top-level `model`.
func (im Importer) codexOverlayHoldsModel(root string) bool {
	data, err := im.readRegular(codexOverlayPath(root))
	if err != nil {
		return false
	}
	overlay := map[string]any{}
	if _, err := toml.Decode(string(data), &overlay); err != nil {
		return false
	}
	_, ok := overlay["model"]
	return ok
}

// settingsModelAlias is the vendor alias the last settings spec that
// gives target a model names, after tiers, or "" for an exact id.
func settingsModelAlias(settings []spec.Entry, tiers map[string]config.ModelTier, target string) string {
	b := spec.Bundle{Settings: slices.Clone(settings)}
	b.ApplyModelTiers(tiers)
	alias := ""
	for _, entry := range b.Settings {
		if adapters.SettingsModel([]spec.Entry{entry}, target) != "" {
			alias = adapters.ModelAliasIn(entry.Meta, target)
		}
	}
	return alias
}

// withoutTopLevelTOMLKey returns raw without its top-level key line, and
// false when the edited text no longer decodes to doc without key, so an
// unusual layout stays untouched.
func withoutTopLevelTOMLKey(raw string, doc map[string]any, key string) (string, bool) {
	stripped := stripTopLevelTOMLKey(raw, key)
	got := map[string]any{}
	if _, err := toml.Decode(stripped, &got); err != nil {
		return raw, false
	}
	delete(got, "hooks")
	delete(got, "mcp_servers")
	want := maps.Clone(doc)
	delete(want, key)
	return stripped, reflect.DeepEqual(got, want)
}

// stripTopLevelTOMLKey removes the single-line `key = value` assignment
// that precedes the first table header in raw.
func stripTopLevelTOMLKey(raw, key string) string {
	lines := strings.Split(raw, "\n")
	inMultiline := ""
	for i, line := range lines {
		if inMultiline != "" {
			if strings.Contains(line, inMultiline) {
				inMultiline = ""
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if isCodexSectionHeader(trimmed) {
			break
		}
		if name, _, found := strings.Cut(trimmed, "="); found && strings.TrimSpace(name) == key {
			if openMultilineDelimiter(line) != "" {
				return raw
			}
			return strings.Join(append(lines[:i:i], lines[i+1:]...), "\n")
		}
		inMultiline = openMultilineDelimiter(line)
	}
	return raw
}

// stripCodexSpecManagedSections removes every `[[hooks.<event>]]` and
// `[mcp_servers.<name>]` table from raw TOML while leaving every other
// byte intact. This preserves multi-line string literals, comments, and
// the author's original key ordering — qualities the BurntSushi encoder
// normalizes away on a decode/encode round-trip.
//
// A section runs from its `[…]` header line up to (but not including)
// the next header line or end-of-file. Lines inside a multi-line string
// (triple-double or triple-single-quote literals) are never treated as
// section headers, so a `[bracketed]` example inside a docstring will
// not split the value.
func stripCodexSpecManagedSections(raw string) string {
	var out strings.Builder
	out.Grow(len(raw))

	lines := strings.Split(raw, "\n")
	skipping := false
	inMultiline := ""
	for i, line := range lines {
		// Track whether we're inside a triple-quoted block.
		// Section-header detection must not fire on lines that are
		// part of a string value.
		if inMultiline != "" {
			if strings.Contains(line, inMultiline) {
				inMultiline = ""
			}
		} else {
			inMultiline = openMultilineDelimiter(line)
		}

		trimmed := strings.TrimSpace(line)
		if inMultiline == "" && isCodexSectionHeader(trimmed) {
			skipping = isManagedSectionHeader(trimmed)
			if skipping {
				continue
			}
		}
		if skipping {
			continue
		}
		out.WriteString(line)
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return collapseBlankLineRuns(out.String())
}

// openMultilineDelimiter returns the triple-quote delimiter that opens
// line when it does not close on the same line; otherwise it returns
// the empty string. The check is deliberately simple: TOML multi-line
// strings rarely appear in the codex overlay (the only common case is
// developer_instructions).
func openMultilineDelimiter(line string) string {
	for _, delim := range []string{`"""`, `'''`} {
		first := strings.Index(line, delim)
		if first < 0 {
			continue
		}
		last := strings.LastIndex(line, delim)
		if last == first {
			return delim
		}
	}
	return ""
}

// isCodexSectionHeader reports whether a trimmed line opens a new TOML
// section (either a regular `[name]` table or an `[[name]]` array of
// tables). Multi-line strings are out-of-scope because they live inside
// a value, not at column zero after a trim.
func isCodexSectionHeader(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "[") {
		return false
	}
	return strings.HasSuffix(trimmed, "]")
}

// isManagedSectionHeader reports whether a section header opens a
// spec-managed table that the overlay should drop. The patterns mirror
// the keys agnostic-ai owns: hooks (lifecycle hooks) and mcp_servers
// (MCP server registrations).
func isManagedSectionHeader(trimmed string) bool {
	switch {
	case strings.HasPrefix(trimmed, "[[hooks."),
		strings.HasPrefix(trimmed, "[[hooks]]"),
		strings.HasPrefix(trimmed, "[hooks."),
		trimmed == "[hooks]",
		strings.HasPrefix(trimmed, "[mcp_servers."),
		trimmed == "[mcp_servers]":
		return true
	}
	return false
}

// collapseBlankLineRuns collapses runs of two or more blank lines down
// to a single blank line so the overlay file stays compact after
// stripping managed sections.
func collapseBlankLineRuns(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	blank := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return strings.TrimRight(out.String(), "\n")
}
