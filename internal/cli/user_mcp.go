package cli

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// userMCPFile is the user file a target reads MCP servers from, and
// the map or table that holds them.
type userMCPFile struct {
	validate    func([]spec.Entry) error
	path        string
	legacy      []string
	format      string
	windowsPath string
	pathEnv     string
	dirEnv      string
	dirFile     string
	// key is the JSON map (mcpServers) or TOML parent table
	// (mcp_servers) holding one entry per server name.
	key string
	// rootFile names the file inside the target's rootEnv directory
	// when that variable is set, for a file that sits beside the
	// default root rather than in it: Claude keeps ~/.claude.json, and
	// $CLAUDE_CONFIG_DIR/.claude.json when the variable is set.
	rootFile string
	// private marks a file created at 0600, such as ~/.claude.json,
	// which holds account state the tool itself keeps private.
	private bool
	// guardRead uses the same disk snapshot for merging and checking
	// whether the tool changed the file before sync writes it.
	guardRead bool
	// retired says why sync no longer writes this file, which import
	// still reads. Sync removes the servers an earlier run wrote there.
	retired string
}

// fileMode is the mode a sync gives the file when it creates it.
func (f userMCPFile) fileMode() fs.FileMode {
	if f.private {
		return 0o600
	}
	return 0o644
}

// mcpPath resolves the target's user MCP file.
func (g userTarget) mcpPath(home string) string {
	if path := strings.TrimSpace(os.Getenv(g.mcp.pathEnv)); path != "" {
		return filepath.Clean(path)
	}
	if dir := strings.TrimSpace(os.Getenv(g.mcp.dirEnv)); dir != "" {
		return filepath.Join(dir, g.mcp.dirFile)
	}
	if g.mcp.rootFile != "" && g.rootEnv != "" {
		root := os.Getenv(g.rootEnv)
		if g.fixedRoot != "" {
			root = g.fixedRoot
		}
		if root != "" && !g.fixedDefault {
			return filepath.Join(root, g.mcp.rootFile)
		}
	}
	preferred := g.path(home, g.mcp.path)
	for _, candidate := range append([]string{g.mcp.path}, g.mcp.legacy...) {
		path := g.path(home, candidate)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return path
		}
	}
	return preferred
}

func (f userMCPFile) pathError() error {
	for _, env := range []string{f.pathEnv, f.dirEnv} {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			if !filepath.IsAbs(value) {
				return fmt.Errorf("%s must be an absolute path", env)
			}
			return nil
		}
	}
	return nil
}

// warnUnsupportedUserMCP names the MCP specs a target in the run
// cannot take at user level.
func warnUnsupportedUserMCP(warn io.Writer, targets []string, mcps []spec.Entry) ([]dropRecord, error) {
	warnings := []dropRecord{}
	for _, target := range targets {
		f := userTargets[target].mcp
		if f.path != "" && f.retired == "" {
			continue
		}
		var names []string
		for _, m := range mcps {
			if m.EmitsTo(target) {
				names = append(names, m.Name)
			}
		}
		if len(names) == 0 {
			continue
		}
		message := "user-level MCP servers are unsupported; skipping " + strings.Join(names, ", ")
		if f.retired != "" {
			message = f.retired + "; skipping " + strings.Join(names, ", ")
		}
		if _, err := fmt.Fprintf(warn, "warning: %s: %s\n", target, message); err != nil {
			return nil, fmt.Errorf("write user-level MCP warning: %w", err)
		}
		warnings = append(warnings, dropRecord{Target: target, Kind: string(spec.KindMCP), Count: len(names), Message: message})
	}
	return warnings, nil
}

// mergeUserMCP plans the MCP servers for one target's user file, one
// whole server record per name, with the ownership rules of settings
// keys: an equal hand-written server is adopted, a different one is a
// conflict, and a recorded server the specs dropped is removed. userMaps
// is what userState.MCPUserMaps records for the target.
func mergeUserMCP(path string, f userMCPFile, base []byte, target string, mcps []spec.Entry, previous map[string]any, userMaps map[string]string, notes *adapters.Notes) (userSettingsMerge, error) {
	if target == "codebuddy" {
		if err := codebuddy.ValidateMCP(adapters.ResolveMCPTransports((spec.Bundle{MCPs: mcps}).For(target).MCPs)); err != nil {
			return userSettingsMerge{}, err
		}
	}
	sources := map[string]string{}
	for _, m := range mcps {
		sources[m.Name] = m.Path
	}
	if f.format == "toml" {
		if target == "codex" {
			shared, _ := spec.SplitAgentOnly((spec.Bundle{MCPs: mcps}).For(target).MCPs)
			dropNotes := notes
			if dropNotes == nil {
				dropNotes = adapters.DiscardNotes
			}
			codex.NoteDroppedMCPFields(shared, dropNotes)
		}
		tables, _ := adapters.UserMCPServerTables(target, mcps, notes)
		if target == "grok" {
			data := base
			if data == nil {
				var err error
				data, err = os.ReadFile(path)
				if err != nil && !os.IsNotExist(err) {
					return userSettingsMerge{}, fmt.Errorf("%s: %w", path, err)
				}
			}
			current, err := textedit.TOMLTableValues(path, f.key, data)
			if err != nil {
				return userSettingsMerge{}, err
			}
			for name, table := range tables {
				desired, err := textedit.TOMLTableValues(path, f.key, []byte(table))
				if err != nil {
					return userSettingsMerge{}, err
				}
				if have, present := current[name]; present && sameMCPServer(target, have, desired[name]) {
					var native strings.Builder
					if err := toml.NewEncoder(&native).Encode(map[string]any{f.key: map[string]any{name: have}}); err != nil {
						return userSettingsMerge{}, fmt.Errorf("%s: render native MCP %s: %w", path, name, err)
					}
					tables[name] = native.String()
				}
			}
		}
		return mergeUserMCPTables(path, target, f.key, base, tables, sources, previous)
	}
	servers, _, err := adapters.CheckedUserMCPServers(target, mcps, notes)
	if err != nil {
		return userSettingsMerge{}, fmt.Errorf("render %s user MCP servers: %w", target, err)
	}
	current := map[string]any{}
	var comparison []userSettingsComparison
	data := base
	if target == "pi" {
		if data == nil {
			read, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				return userSettingsMerge{}, fmt.Errorf("read %s: %w", path, err)
			}
			data = read
		}
		if data == nil {
			data = []byte{}
		}
		values, err := settingsValues(path, "json", data)
		if err != nil {
			return userSettingsMerge{}, err
		}
		current, err = importer.PiMCPMap(path, data, f.key)
		if err != nil {
			return userSettingsMerge{}, err
		}
		values[f.key] = current
		comparison = []userSettingsComparison{{current: values, equal: func(a, b any) bool { return sameMCPServer("pi", a, b) }}}
		base = data
	} else if data != nil || projectfs.FileExists(path) {
		if data == nil {
			var err error
			if data, err = os.ReadFile(path); err != nil {
				return userSettingsMerge{}, fmt.Errorf("read %s: %w", path, err)
			}
		}
		values, err := settingsValues(path, "json", data)
		if err != nil {
			return userSettingsMerge{}, err
		}
		current, _ = values[f.key].(map[string]any)
		if f.retired != "" {
			// The vendor CLI re-saves every server in full; the one
			// sync wrote still goes.
			comparison = []userSettingsComparison{{current: values, equal: func(a, b any) bool { return sameMCPServer(target, a, b) }}}
		}
	}
	var want []userSetting
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		if strings.Contains(name, ".") {
			adapters.NoteSettingsFieldNoOp(target, "mcp "+name, 1, "a server name with a dot cannot be a key of the user MCP map here; rename the spec", notes)
			continue
		}
		value := servers[name]
		// A hand-written server that means the same is kept as written.
		if have, ok := current[name]; ok && sameMCPServer(target, have, value) {
			value = have
		}
		want = append(want, userSetting{target: target, key: f.key + "." + name, value: value, field: "mcp", source: sources[name]})
	}
	text, present := jsonObjectText(data, f.key)
	switch {
	case !present:
		userMaps = nil
	case len(previous) == 0:
		userMaps = map[string]string{f.key: text}
	}
	var parents jsonParents
	if kept, ok := userMaps[f.key]; ok {
		parents.keep = map[string]string{f.key: matchLineEnding(kept, string(data))}
	} else {
		parents.created = []string{f.key}
	}
	m, err := mergeUserSettingsKeeping(path, "json", base, want, previous, &parents, comparison...)
	m.userMaps = userMaps
	return m, err
}

// jsonObjectText reports whether data holds an object at key, with its
// text when there is nothing in it. Entries and comments stay out: they
// can hold secrets, and an edit keeps them in the file anyway.
func jsonObjectText(data []byte, key string) (string, bool) {
	text := string(data)
	open, closing, entries, ok := jsonContainerSpan(text, key)
	if !ok || text[open] != '{' {
		return "", false
	}
	if entries > 0 || strings.TrimSpace(text[open+1:closing]) != "" {
		return "", true
	}
	return text[open : closing+1], true
}

// matchLineEnding gives text the line ending of file, which a tool may
// have rewritten since text was recorded. A file that mixes both keeps
// text as it is.
func matchLineEnding(text, file string) string {
	lf := strings.ReplaceAll(text, "\r\n", "\n")
	switch strings.Count(file, "\r\n") {
	case 0:
		return lf
	case strings.Count(file, "\n"):
		return strings.ReplaceAll(lf, "\n", "\r\n")
	}
	return text
}

// mergeUserMCPTables is mergeUserMCP for TOML tables under parent.
func mergeUserMCPTables(path, target, parent string, base []byte, tables, sources map[string]string, previous map[string]any) (userSettingsMerge, error) {
	data := base
	if data == nil {
		read, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			if len(tables) == 0 {
				return userSettingsMerge{}, nil
			}
		case err != nil:
			return userSettingsMerge{}, fmt.Errorf("read %s: %w", path, err)
		}
		data = read
	}
	current, err := textedit.TOMLTableValues(path, parent, data)
	if err != nil {
		return userSettingsMerge{}, err
	}
	m := userSettingsMerge{owned: map[string]any{}}
	set := map[string]string{}
	var order, remove []string
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		desired, err := textedit.TOMLTableValues(path, parent, []byte(tables[name]))
		if err != nil {
			return userSettingsMerge{}, err
		}
		value := jsonvalue.JSONRoundTrip(desired[name])
		have, present := current[name]
		recorded, owned := previous[name]
		key := parent + "." + name
		switch {
		case !present:
			m.changes = append(m.changes, "add ["+key+"]")
			set[name], order = tables[name], append(order, name)
		case jsonvalue.SameSetting(have, value):
			if !owned || !jsonvalue.SameSetting(recorded, value) {
				m.adopted = append(m.adopted, "["+key+"]")
			}
		// Exact before canonical: a table equal to what sync recorded is
		// still sync's own, so a key it once wrote and no longer does
		// goes, while a key the user added stops the next spec change.
		case owned && jsonvalue.SameSetting(have, recorded):
			m.changes = append(m.changes, "replace ["+key+"]")
			set[name], order = tables[name], append(order, name)
		case sameMCPServer(target, have, value):
			if !owned || !jsonvalue.SameSetting(recorded, value) {
				m.adopted = append(m.adopted, "["+key+"]")
			}
		default:
			m.changes = append(m.changes, "overwrite ["+key+"]")
			m.conflicts = append(m.conflicts, fmt.Sprintf("[%s] was written outside agnostic-ai and differs from %s; remove it or make the spec match", key, sources[name]))
			set[name], order = tables[name], append(order, name)
		}
		m.owned[name] = value
	}
	for _, name := range slices.Sorted(maps.Keys(previous)) {
		if _, ok := tables[name]; ok {
			continue
		}
		if have, ok := current[name]; ok && sameMCPServer(target, have, previous[name]) {
			m.changes = append(m.changes, "remove ["+parent+"."+name+"]")
			remove = append(remove, name)
		}
	}
	if len(order) == 0 && len(remove) == 0 {
		return m, nil
	}
	if m.data, err = textedit.EditTOMLTables(path, data, parent, order, set, remove); err != nil {
		return m, err
	}
	// A server written as dotted keys or an inline table has no header
	// block to replace, so the edit would define it twice.
	if _, err := toml.Decode(string(m.data), new(map[string]any)); err != nil {
		return m, fmt.Errorf("%s: an MCP server is defined outside its own [%s.<name>] table; move it into one, then sync: %w", path, parent, err)
	}
	if m.data == nil {
		m.data = []byte{}
	}
	return m, nil
}

// sameMCPServer reports whether two user MCP entries of target mean the
// same server: equal once each is spelled the canonical way, so a
// hand-written entry that leaves out an implied `type`, or Copilot's
// default `tools: ["*"]`, counts as what sync would write.
func sameMCPServer(target string, a, b any) bool {
	return jsonvalue.SameSetting(canonicalMCPServer(target, a), canonicalMCPServer(target, b))
}

func canonicalMCPServer(target string, v any) any {
	var exposure any
	if target == "pi" {
		if server, ok := v.(map[string]any); ok {
			exposure = canonicalPiToolExposure(server["toolExposure"])
		}
	}
	server, ok := jsonvalue.JSONRoundTrip(v).(map[string]any)
	if !ok {
		return v
	}
	out := maps.Clone(server)
	if target == "kimi" {
		return canonicalKimiServer(out)
	}
	if target == "vibe" {
		canonical, _ := adapters.CanonicalUserArrayRecord(target, "mcp_servers", out).(map[string]any)
		out = canonical
		delete(out, "name")
		if transport, ok := out["transport"].(string); ok {
			delete(out, "transport")
			if transport == "streamable-http" || transport == "http" {
				out["type"] = "http"
			} else {
				out["type"] = transport
			}
		}
	}
	if target == "pi" {
		delete(out, "toolExposure")
		if out["exposure"] == "codemode" || out["exposure"] == "codemode-deferred" {
			delete(out, "exposure")
		}
		if exposure != nil {
			out["toolExposure"] = exposure
		}
		if out["enabled"] == true {
			delete(out, "enabled")
		}
		if out["type"] == "streamable-http" {
			out["type"] = "http"
		}
	}
	switch target {
	case "antigravity", "cline", "windsurf":
		if out["disabled"] == false {
			delete(out, "disabled")
		}
	}
	switch target {
	case "cline":
		importer.NormalizeClineMCPEntry(out)
	case "windsurf":
		importer.NormalizeWindsurfMCPEntry(out)
	}
	// An empty list or map, such as args: [], says nothing.
	for key, value := range out {
		if emptyJSONContainer(value) {
			delete(out, key)
		}
	}
	if target == "openhands" {
		return importer.CanonicalOpenHandsServer(out)
	}
	if target == "codebuddy" {
		if kind, err := codebuddy.MCPType(out); err == nil {
			out["type"] = kind
		}
		return out
	}
	if target == "codex" {
		// Codex reads neither key (#2999), so sync no longer writes them.
		delete(out, "description")
		delete(out, "roots")
		return out
	}
	if target == "grok" {
		return canonicalGrokServer(out)
	}
	_, hasCommand := out["command"]
	_, hasURL := out["url"]
	if target == "qoder" && out["type"] == "streamable-http" {
		out["type"] = "http"
	}
	switch kind, _ := out["type"].(string); {
	case target == "gemini" || target == "qwen":
		// httpUrl is streamable HTTP; url is SSE unless type says http.
		if url, ok := out["httpUrl"]; ok {
			delete(out, "httpUrl")
			out["url"], out["type"] = url, "http"
		} else if hasURL && kind == "" {
			out["type"] = "sse"
		}
	case hasCommand && (kind == "stdio" || kind == "local"):
		delete(out, "type")
	case hasURL && kind == "http":
		delete(out, "type")
	}
	if target == "copilot" {
		if tools, ok := out["tools"].([]any); ok && len(tools) == 1 && tools[0] == "*" {
			delete(out, "tools")
		}
	}
	return out
}

// canonicalKimiServer spells a Kimi entry with its transport stated and
// without the defaults Kimi implies. It changes out.
func canonicalKimiServer(out map[string]any) map[string]any {
	transport, _ := out["transport"].(string)
	if transport == "" {
		if _, ok := out["command"]; ok {
			transport = "stdio"
		} else if _, ok := out["url"]; ok {
			transport = "http"
		}
	}
	out["transport"] = transport
	if out["enabled"] == true {
		delete(out, "enabled")
	}
	for _, key := range []string{"args", "env", "headers", "disabledTools"} {
		if emptyJSONContainer(out[key]) {
			delete(out, key)
		}
	}
	return out
}

// canonicalGrokServer spells a Grok entry with a remote server's type stated
// and without the keys Grok implies or ignores. It changes out.
func canonicalGrokServer(out map[string]any) map[string]any {
	delete(out, "description")
	if enabled, ok := out["enabled"].(bool); ok && enabled {
		delete(out, "enabled")
	}
	if url, ok := out["url"].(string); ok {
		kind, _ := out["type"].(string)
		if kind == "" {
			kind = "http"
			if strings.HasSuffix(url, "/sse") {
				kind = "sse"
			}
		}
		if kind == "streamable-http" {
			kind = "http"
		}
		out["type"] = kind
	}
	if out["command"] != nil {
		delete(out, "type")
	}
	return out
}
