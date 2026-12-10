package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/gemini"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	geminiMainFile    = "GEMINI.md"
	geminiCommandsDir = ".gemini/commands"
	geminiSettings    = ".gemini/settings.json"
	// geminiAgentsDir is Gemini CLI's native project-level subagent
	// directory: "Project-level: `.gemini/agents/*.md` (Shared with your
	// team)" (geminicli.com/docs/core/subagents, #733).
	geminiAgentsDir = ".gemini/agents"
)

// importFromGemini reads an existing Gemini CLI project (root GEMINI.md
// plus any nested <dir>/GEMINI.md, `.gemini/agents/`,
// `.gemini/commands/`, `.gemini/skills/`, `.gemini/settings.json`, a
// hand-authored `.geminiignore`) under root and writes specs into the
// configured source directories. Every directory is read on its own, so
// a project carrying both a subagent and a slash command imports both.
func importFromGemini(root string, src config.Sources) error {
	return importFromGeminiWithAccess(root, src, projectfs.Access{})
}

func importFromGeminiWithAccess(root string, src config.Sources, files projectfs.Access) error {
	im := importer{files: files}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Hooks, src.MCPs, src.Commands); err != nil {
		return err
	}
	rules, err := importGeminiRulesWithAccess(root, importSourcePath(root, src.Rules), src, files)
	if err != nil {
		return err
	}
	agents, err := im.importGeminiAgents(root, importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	commands, err := im.importGeminiCommands(root, importSourcePath(root, src.Commands))
	if err != nil {
		return err
	}
	skills, err := im.importSkillFolders(root, filepath.Join(root, ".gemini", "skills"), importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	mcps, hooks, err := im.importGeminiSettings(root, importSourcePath(root, src.MCPs), importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	if err := im.captureHookScripts(root, "gemini"); err != nil {
		return err
	}
	settings, err := im.importPortableSettings(root, geminiSettings, importSourcePath(root, src.Settings), portableSettingsShape{target: "gemini", nestedModel: true})
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "gemini", src)
	if err != nil {
		return err
	}
	if _, err := mirrorMainFileWithAccess(root, geminiMainFile, files); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindMCP: mcps, spec.KindHook: hooks, spec.KindCommand: commands, spec.KindIgnore: ignores, spec.KindSettings: settings}, "")
	return nil
}

// importGeminiRules walks the project for GEMINI.md files and writes
// one rule per ## section into dstDir. Rules from <dir>/GEMINI.md
// inherit `globs: <dir>/**`, mirroring the codex importer. Slug
// collisions across files are deduplicated.
func importGeminiRules(root, dstDir string, src config.Sources) (int, error) {
	return importGeminiRulesWithAccess(root, dstDir, src, projectfs.Access{})
}

func importGeminiRulesWithAccess(root, dstDir string, src config.Sources, files projectfs.Access) (int, error) {
	return importHierarchicalInstructionRulesWithAccess(root, dstDir, src, geminiMainFile, files)
}

// importGeminiAgents reads Gemini's native subagent directory,
// `.gemini/agents/*.md`, and copies each file into the agents source
// dir with the agnostic-ai provenance header stripped. Every
// frontmatter key round-trips verbatim, the same way the junie and
// qoder agent readers handle their own native directories. A missing
// directory imports nothing.
func importGeminiAgents(root, dstDir string) (int, error) {
	return importer{}.importGeminiAgents(root, dstDir)
}

func (im importer) importGeminiAgents(root, dstDir string) (int, error) {
	src := filepath.Join(root, geminiAgentsDir)
	if !dirExists(src) {
		return 0, nil
	}
	return im.importFlatMarkdownFilesAt(src, dstDir, reconciledAllSpecFields, func(data []byte, dst string) ([]byte, error) {
		data, err := im.importPortableAgentKey(data, dst, "gemini", "max_turns", "maxTurns", false)
		if err != nil {
			return nil, err
		}
		if data, err = im.importScopedRename(data, dst, "gemini", "mcp_servers", "mcpServers"); err != nil {
			return nil, err
		}
		if data, err = im.importScopedTargetKeys(data, dst, "gemini"); err != nil {
			return nil, err
		}
		if im.specScopesKey(dst, "gemini", "tools") {
			return data, nil
		}
		return importNativeAgentTools(data, "gemini", "tools")
	})
}

// importGeminiCommands reads `.gemini/commands/**/*.toml` and writes one
// command spec per file into dstDir. A file in a subfolder, such as
// `git/commit.toml`, imports as `git:commit`, the name Gemini gives it,
// into `git-commit.md`. The `prompt` field becomes the
// body; `description` is preserved in frontmatter. A missing directory
// imports nothing.
//
// This runs on every import, independent of `.gemini/agents/`. Reading
// the TOMLs only when the agents directory was absent meant a project
// with even one subagent lost every command it had, silently (#750).
//
// A project synced before #733 emitted its agents as TOMLs at this
// path, and those import as commands rather than agents. The directory
// is the one Gemini documents for slash commands ("Project commands
// (local): Located in `<your-project-root>/.gemini/commands/`",
// geminicli.com/docs/cli/custom-commands), so that is the kind the file
// reads back as, and a re-sync writes it to the same path either way.
func (im importer) importGeminiCommands(root, dstDir string) (int, error) {
	src := filepath.Join(root, geminiCommandsDir)
	count := 0
	used := map[string]int{}
	err := filepath.WalkDir(src, func(full string, entry fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) && full == src {
			return nil
		}
		if walkErr != nil {
			return fmt.Errorf("read %s: %w", full, walkErr)
		}
		if entry.IsDir() && isPackagesDir(entry.Name()) {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".toml") {
			return nil
		}
		data, err := im.readRegular(full)
		if err != nil {
			return fmt.Errorf("read %s: %w", full, err)
		}
		rel, err := filepath.Rel(src, full)
		if err != nil {
			return fmt.Errorf("resolve command %s: %w", full, err)
		}
		desc, extra, body := parseGeminiCommandTOML(string(data))
		name := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ".toml"), "/", ":")
		out := filepath.Join(dstDir, dedupSlug(used, strings.ReplaceAll(name, ":", "-"))+".md")
		if err := im.writeGeminiCommandMD(out, name, desc, extra, body); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

// parseGeminiCommandTOML reads a Gemini command file as TOML, so an
// escape such as `\\(` in a `"""` prompt decodes to the `\(` Gemini
// runs; the emitter escapes it again on sync. Keys other than
// `description` and `prompt` come back as extra, which sync writes from
// an `x-gemini` block. A file that is not valid TOML falls back to the
// line scan below, so a hand-written near miss still imports its text.
func parseGeminiCommandTOML(s string) (description string, extra map[string]any, body string) {
	var doc map[string]any
	if _, err := toml.Decode(s, &doc); err == nil {
		description, _ = doc["description"].(string)
		body, _ = doc["prompt"].(string)
		body = strings.TrimRight(body, "\n")
		for k, v := range doc {
			if k == "description" || k == "prompt" {
				continue
			}
			if extra == nil {
				extra = map[string]any{}
			}
			extra[k] = v
		}
		if body == "" {
			body = strings.TrimSpace(s)
		}
		return description, extra, body
	}
	description = extractTOMLString(s, "description")
	body = extractTOMLMultiline(s, "prompt")
	if body == "" {
		body = extractTOMLString(s, "prompt")
	}
	if body == "" {
		body = strings.TrimSpace(s)
	}
	return description, nil, body
}

// writeGeminiCommandMD writes one command spec, with extra under
// `x-gemini` so the keys reach the same TOML on sync.
func (im importer) writeGeminiCommandMD(path, name, description string, extra map[string]any, body string) error {
	if len(extra) == 0 {
		return im.writeAgentMD(path, name, description, body)
	}
	front := map[string]any{"name": name, "x-gemini": extra}
	if description != "" {
		front["description"] = description
	}
	raw, err := yaml.Marshal(front)
	if err != nil {
		return fmt.Errorf("render %s: %w", path, err)
	}
	doc := "---\n" + string(raw) + "---\n\n" + strings.TrimRight(body, "\n") + "\n"
	if err := im.importWriteSpecMarkdown(path, []byte(doc), 0o644, slicedAgentFields); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// extractTOMLString finds `key = "value"` and returns value. Empty if
// not present. Does not handle escapes; gemini emitter does not write
// them. The key boundary is enforced so a search for `description`
// does not match `description-extra`.
func extractTOMLString(s, key string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, key) {
			continue
		}
		after := line[len(key):]
		if after == "" || (after[0] != '=' && after[0] != ' ' && after[0] != '\t') {
			continue
		}
		rest := strings.TrimSpace(after)
		rest = strings.TrimPrefix(rest, "=")
		rest = strings.TrimSpace(rest)
		// A triple-quoted block opens here; extractTOMLMultiline owns it.
		if strings.HasPrefix(rest, "\"\"\"") {
			continue
		}
		if strings.HasPrefix(rest, "\"") && strings.HasSuffix(rest, "\"") && len(rest) >= 2 {
			return rest[1 : len(rest)-1]
		}
	}
	return ""
}

// extractTOMLMultiline finds `key = """\n...\n"""` and returns the
// inner block. Returns empty if not present.
func extractTOMLMultiline(s, key string) string {
	open := key + " = \"\"\""
	_, after, ok := strings.Cut(s, open)
	if !ok {
		return ""
	}
	rest := after
	rest = strings.TrimPrefix(rest, "\n")
	end := strings.Index(rest, "\"\"\"")
	if end < 0 {
		return strings.TrimSpace(rest)
	}
	return strings.TrimRight(rest[:end], "\n")
}

// importGeminiSettings reads `.gemini/settings.json` and writes one
// yaml per `mcpServers` entry and one yaml per `hooks.<event>` entry.
// Returns (mcps, hooks, err).
func (im importer) importGeminiSettings(root, mcpDst, hooksDst string) (int, int, error) {
	src := filepath.Join(root, geminiSettings)
	doc, found, err := readNativeJSONWithImporter[map[string]any](im, src, false)
	if err != nil || !found {
		return 0, 0, err
	}
	mcps := 0
	if servers, ok := doc["mcpServers"].(map[string]any); ok {
		clean := map[string]any{}
		var skipped []mcpLiteralRef
		for k, v := range servers {
			if sub, ok := v.(map[string]any); ok {
				if field := geminiOAuthCredential(sub["oauth"]); field != "" {
					skipped = append(skipped, mcpLiteralRef{server: k, field: field, leftOut: true})
					continue
				}
				normalizeGeminiMCP(sub)
				clean[k] = sub
			}
		}
		n, err := im.writeMCPYAMLs("gemini", clean, mcpDst)
		if err != nil {
			return n, 0, err
		}
		reportMCPLiteralRefs(skipped)
		mcps = n
	}
	hooks := 0
	if hooksMap, ok := doc["hooks"].(map[string]any); ok {
		n, err := im.writeGeminiHooks(hooksMap, hooksDst)
		if err != nil {
			return mcps, n, err
		}
		hooks = n
	}
	return mcps, hooks, nil
}

func geminiOAuthCredential(oauth any) string {
	var normalize func(any) any
	normalize = func(value any) any {
		switch value := value.(type) {
		case string:
			return spec.EnvRefDollar.Read(value, spec.EnvRefReading{Unbraced: true})
		case map[string]any:
			out := make(map[string]any, len(value))
			for key, item := range value {
				out[key] = normalize(item)
			}
			return out
		case []any:
			out := make([]any, len(value))
			for i, item := range value {
				out[i] = normalize(item)
			}
			return out
		default:
			return value
		}
	}
	return mcpOAuthCredential(normalize(oauth))
}

func normalizeGeminiMCP(server map[string]any) {
	normalizeGeminiTransport(server)
	if oauth, ok := server["oauth"]; ok {
		native, _ := server["x-gemini"].(map[string]any)
		if native == nil {
			native = map[string]any{}
		}
		native["oauth"] = oauth
		server["x-gemini"] = native
		delete(server, "oauth")
	}
}

// writeGeminiHooks writes one yaml per `hooks.<event>[i]` entry into
// dstDir. Filenames come from hookSpecName so the same hook lands at
// the same path across re-imports.
func (im importer) writeGeminiHooks(hooks map[string]any, dstDir string) (int, error) {
	events := slices.Sorted(maps.Keys(hooks))
	count := 0
	usedNames := map[string]bool{}
	for _, event := range events {
		entries, ok := hooks[event].([]any)
		if !ok {
			continue
		}
		for _, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			doc := geminiHookSpec(event, entry)
			if doc == nil {
				continue
			}
			name, _ := doc["name"].(string)
			base := name
			for suffix := 2; usedNames[name]; suffix++ {
				name = fmt.Sprintf("%s-%d", base, suffix)
			}
			usedNames[name] = true
			doc["name"] = name
			if err := im.writeHookSpecFile(dstDir, name, doc); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

func geminiHookSpec(event string, definition map[string]any) map[string]any {
	matcher, _ := definition["matcher"].(string)
	var handlers []any
	var commands []string
	if raw, nested := definition["hooks"]; nested {
		entries, _ := raw.([]any)
		for _, entry := range entries {
			handler, ok := entry.(map[string]any)
			if !ok || handler["type"] != "command" {
				continue
			}
			command, _ := handler["command"].(string)
			if command != "" && !gemini.IsProtectHookCommand(command) && !importLocal.dropsHookCommand("gemini", event, matcher, command) {
				dropHookTargetEnv(handler, "gemini")
				handlers = append(handlers, handler)
				commands = append(commands, command)
			}
		}
		if len(handlers) == 0 {
			return nil
		}
	} else {
		// Older agnostic-ai versions emitted flat command entries.
		command, _ := definition["command"].(string)
		if command != "" && importLocal.dropsHookCommand("gemini", event, matcher, command) {
			return nil
		}
		handlers = []any{definition}
		if command != "" {
			commands = append(commands, command)
		}
	}
	doc := map[string]any{
		"name": hookSpecName(event, matcher, commands), "event": event, "target": "gemini",
	}
	if matcher != "" {
		doc["matcher"] = matcher
	}
	native := map[string]any{}
	if sequential, ok := definition["sequential"].(bool); ok {
		native["sequential"] = sequential
	}
	if len(handlers) > 1 {
		// Flattening a group would lose per-handler metadata and ordering.
		native["hooks"] = handlers
	} else {
		handler, _ := handlers[0].(map[string]any)
		for _, key := range []string{"command", "description"} {
			if value, _ := handler[key].(string); value != "" {
				doc[key] = value
			}
		}
		if name, _ := handler["name"].(string); name != "" {
			native["name"] = name
		}
		if env, ok := handler["env"].(map[string]any); ok {
			native["env"] = env
		}
		if timeout, ok := handler["timeout"].(float64); ok {
			seconds := timeout / 1000
			if seconds == float64(int(seconds)) {
				doc["timeout"] = int(seconds)
			} else {
				native["timeout"] = timeout
			}
		}
	}
	if len(native) > 0 {
		doc["x-gemini"] = native
	}
	return doc
}
