package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/copilot"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

var (
	copilotMainFile        = filepath.Join(".github", "copilot-instructions.md")
	copilotInstructionsDir = filepath.Join(".github", "instructions")
	copilotAgentsDir       = filepath.Join(".github", "agents")
	copilotChatmodesDir    = filepath.Join(".github", "chatmodes")
	copilotHooksDir        = filepath.Join(".github", "hooks")
	CopilotMCPFile         = filepath.Join(".vscode", "mcp.json")
	copilotCLIMCPFile      = filepath.Join(".github", "mcp.json")
	copilotSettingsFile    = filepath.Join(".github", "copilot", "settings.json")
)

// copilotSkillsDirs lists the three project skill directories the
// CLI loads, in native precedence order (first duplicate name wins).
var copilotSkillsDirs = []string{
	filepath.Join(".github", "skills"),
	filepath.Join(".agents", "skills"),
	filepath.Join(".claude", "skills"),
}

var copilotSettingsKeys = []string{"enabledPlugins", "extraKnownMarketplaces", "disabledMcpServers"}

const (
	copilotInstructionSuffix = ".instructions.md"
	copilotRootMCPFile       = ".mcp.json"
	copilotChatmodeSuffix    = ".chatmode.md"
)

// ImportFromCopilot reads an existing GitHub Copilot project
// (`.github/copilot-instructions.md`, `.github/instructions/`,
// `.github/chatmodes/`, `.github/prompts/`, every directory in copilotSkillsDirs,
// `.github/copilot/settings.json`, `.vscode/mcp.json`, `.github/mcp.json`, and `.mcp.json`)
// under root and writes specs into the configured source directories.
func (im Importer) ImportFromCopilot(root string, src config.Sources, cfg *config.Config) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Hooks, src.MCPs, src.Settings); err != nil {
		return err
	}
	counts, err := im.importCopilotRules(root, src)
	if err != nil {
		return err
	}
	agents, err := im.importCopilotAgents(root, im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := im.importCopilotSkills(root, src, cfg)
	if err != nil {
		return err
	}
	chatmodes, err := im.importCopilotChatmodes(root, im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	commands, err := im.importCopilotPrompts(root, im.importSourcePath(root, src.Commands))
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(root, copilotSettingsFile)
	native, found, err := readNativeJSONWithImporter[map[string]any](im, settingsPath, true)
	if err != nil {
		return err
	}
	mcps, err := im.importCopilotMCP(root, im.importSourcePath(root, src.MCPs), native)
	if err != nil {
		return err
	}
	hooks, err := im.importCopilotHooks(root, im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	var settings int
	if found {
		shape := portableSettingsShape{target: "copilot", effortKey: "effortLevel", hatchKeys: copilotSettingsKeys}
		settings, err = im.importPortableSettingsDoc(settingsPath, im.importSourcePath(root, src.Settings), native, shape)
		if err != nil {
			return err
		}
	}
	if _, err := im.MirrorMainFile(root, copilotMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: counts.rules, spec.KindAgent: counts.agents + agents + chatmodes, spec.KindSkill: counts.skills + skills, spec.KindCommand: commands, spec.KindHook: hooks, spec.KindMCP: mcps, spec.KindSettings: settings}, "")
	noteImportedOnceDuplicates(root, "copilot", cfg, im.output())
	return nil
}

// importCopilotHooks reads every repository hook file and writes one
// target-scoped spec per native handler. Copilot's event arrays do not group
// handlers, so separate specs preserve HTTP, prompt, and command payloads.
func (im Importer) importCopilotHooks(root, dstDir string) (int, error) {
	dir := filepath.Join(root, copilotHooksDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", dir, err)
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := im.readRegular(path)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", path, err)
		}
		var native struct {
			Hooks map[string][]map[string]any `json:"hooks"`
		}
		if err := json.Unmarshal(data, &native); err != nil {
			return count, fmt.Errorf("parse %s: %w", path, err)
		}
		events := slices.Sorted(maps.Keys(native.Hooks))
		for _, event := range events {
			for _, handler := range native.Hooks[event] {
				doc := NormalizeCopilotHook(event, handler)
				if doc == nil {
					continue
				}
				payload, err := json.Marshal(handler)
				if err != nil {
					return count, fmt.Errorf("marshal %s hook: %w", event, err)
				}
				matcher, _ := handler["matcher"].(string)
				name := HookSpecName(event, matcher, []string{string(payload)})
				doc["name"], doc["target"] = name, "copilot"
				if err := im.WriteHookSpecFile(dstDir, name, doc); err != nil {
					return count, err
				}
				count++
			}
		}
	}
	return count, nil
}

func NormalizeCopilotHook(event string, native map[string]any) map[string]any {
	DropHookTargetEnv(native, "copilot")
	kind, _ := native["type"].(string)
	if kind == "" {
		kind = "command"
	}
	doc := map[string]any{"event": event, "type": kind}
	// `cwd` and `env` are Copilot's own command-hook fields, emitted
	// since #888 and read back here so the round trip is closed.
	for _, key := range []string{"matcher", "url", "headers", "allowedEnvVars", "prompt", "cwd", "env"} {
		if value, exists := native[key]; exists {
			doc[key] = value
		}
	}
	if timeout, exists := native["timeoutSec"]; exists {
		doc["timeout"] = timeout
	} else if timeout, exists := native["timeout"]; exists {
		doc["timeout"] = timeout
	}
	switch kind {
	case "command":
		cwd, _ := native["cwd"].(string)
		command, _ := native["bash"].(string)
		if command == "" {
			command, _ = native["command"].(string)
		}
		if windows, _ := native["powershell"].(string); windows != "" {
			cwd, _ := native["cwd"].(string)
			doc["commandWindows"] = copilot.ScriptFromCwd(windows, cwd)
		} else if fallback, _ := native["command"].(string); fallback != "" && fallback != command {
			doc["commandWindows"] = copilot.ScriptFromCwd(fallback, cwd)
		}
		// A wrapped command came from a portable hook; only that form
		// syncs the wrapper back.
		matcher, _ := native["matcher"].(string)
		if on, match, ok := spec.WrappedPortableHook("copilot", event, matcher); ok {
			if options, inner, wrapped := copilot.UnwrapPortableCommand(command, cwd); wrapped {
				command = inner
				delete(doc, "event")
				delete(doc, "matcher")
				doc["on"] = on
				if match != "" {
					doc["match"] = match
				}
				if slices.Contains(options, "--decision") {
					doc["decision"] = spec.StdoutDecision
				}
			}
		}
		command = copilot.ScriptFromCwd(command, cwd)
		if command == "" {
			command, _ = native["exec"].(string)
			var args []string
			raw, exists := native["args"]
			if exists {
				doc["args"] = raw
			}
			list, isList := raw.([]any)
			ok := !exists || isList
			for _, item := range list {
				text, isText := item.(string)
				ok = ok && isText
				args = append(args, text)
			}
			if ok {
				var restored []string
				command, restored = copilot.ExecFromCwd(command, args, cwd)
				if exists {
					doc["args"] = restored
				}
			}
		}
		if command == "" {
			return nil
		}
		doc["command"] = command
	case "http":
		if url, _ := native["url"].(string); url == "" {
			return nil
		}
	case "prompt":
		if prompt, _ := native["prompt"].(string); prompt == "" {
			return nil
		}
	default:
		return nil
	}
	return doc
}

var frontmatterNameRE = regexp.MustCompile(`(?m)^name:[ \t]*(.*?)[ \t]*$`)

// copilotAgentIdentity keeps an agent named after its file. A profile's
// `name` is the display name VS Code shows ("If not specified, the file
// name is used"), so `name: Data` in data.md moves to x-copilot.name and
// the spec is named data, which sync writes back to data.md.
func copilotAgentIdentity(doc, stem string) string {
	rest, ok := strings.CutPrefix(doc, "---\n")
	if !ok {
		return doc
	}
	front, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return doc
	}
	m := frontmatterNameRE.FindStringSubmatchIndex(front)
	if m == nil {
		return doc
	}
	display := strings.Trim(front[m[2]:m[3]], `"'`)
	if display == stem || strings.Contains(front, "x-copilot:") {
		return doc
	}
	front = front[:m[0]] + "name: " + stem + front[m[1]:] + "\nx-copilot:\n  name: " + strconv.Quote(display)
	return "---\n" + front + "\n---\n" + body
}

// copilotAgentNativeKeys moves the native profile keys that have no
// portable field (`user-invocable`, `disable-model-invocation`, `hooks`,
// ...) under `x-copilot`, the only place the emitter reads them from.
func copilotAgentNativeKeys(doc string, specExists bool) (string, error) {
	meta, body := textedit.SplitMdcFrontmatter([]byte(doc))
	scoped, _ := meta["x-copilot"].(map[string]any)
	moved := false
	for key, value := range meta {
		if copilotAgentFields.keys[key] || key == "x-copilot" || strings.HasPrefix(key, "x-") {
			continue
		}
		if scoped == nil {
			scoped = map[string]any{}
		}
		if _, set := scoped[key]; !set {
			scoped[key] = value
		}
		delete(meta, key)
		moved = true
	}
	// An empty block tells the merge those keys were deleted from the native file.
	if !moved && (!specExists || scoped != nil || len(meta) == 0) {
		return doc, nil
	}
	if scoped == nil {
		scoped = map[string]any{}
	}
	meta["x-copilot"] = scoped
	out, err := writeFrontmatter(meta, body)
	return string(out), err
}

// importCopilotAgents copies every native agent profile under
// `.github/agents/` into the agents source dir. Both documented
// filename forms are accepted (`<name>.agent.md` and `<name>.md`); the
// `.agent` infix is dropped so the spec lands at `<agents>/<name>.md`.
// The agnostic-ai provenance header is stripped when present.
func (im Importer) importCopilotAgents(root, dstDir string) (int, error) {
	src := filepath.Join(root, copilotAgentsDir)
	entries, err := os.ReadDir(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".md"), ".agent")
		srcPath := filepath.Join(src, e.Name())
		data, err := im.readRegular(srcPath)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", srcPath, err)
		}
		dst := filepath.Join(dstDir, name+".md")
		body := copilotAgentIdentity(header.Strip(string(data)), name)
		_, statErr := os.Stat(dst)
		body, err = copilotAgentNativeKeys(body, statErr == nil)
		if err != nil {
			return count, fmt.Errorf("translate %s: %w", srcPath, err)
		}
		if err := im.importWriteSpecMarkdown(dst, []byte(body), 0o644, copilotAgentFields); err != nil {
			return count, fmt.Errorf("write %s: %w", dst, err)
		}
		count++
	}
	return count, nil
}

type copilotCounts struct{ rules, agents, skills int }

// importCopilotRules prefers `.github/instructions/*.instructions.md`
// (one file becomes one rule, agent, or skill depending on filename
// prefix; `applyTo:` frontmatter translates to `globs:`). Falls back
// to slicing `.github/copilot-instructions.md` on `## ` headings when
// no instructions dir exists.
func (im Importer) importCopilotRules(root string, src config.Sources) (copilotCounts, error) {
	var c copilotCounts
	instrDir := filepath.Join(root, copilotInstructionsDir)
	if im.dirExists(instrDir) {
		return im.importCopilotInstructions(instrDir, root, src)
	}
	n, err := im.sliceMirroredMainFile(root, copilotMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return c, err
	}
	c.rules = n
	return c, nil
}

// importCopilotInstructions reads every *.instructions.md under src
// and routes it by filename prefix:
//   - `agent-<name>.instructions.md` → <agents>/<name>.md
//   - `skill-<name>.instructions.md` → <skills>/<name>.md
//   - `<name>.instructions.md`       → <rules>/<name>.md
//
// `applyTo` (Copilot's path glob) translates to `globs`. The catch-all
// `**` is dropped since it carries no scope.
func (im Importer) importCopilotInstructions(src, root string, sources config.Sources) (copilotCounts, error) {
	var c copilotCounts
	walkErr := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if path != src && leftOutOfImport(d.Name(), d.IsDir()) {
			return skipLeftOut(d.IsDir())
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), copilotInstructionSuffix) {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		base := strings.TrimSuffix(d.Name(), copilotInstructionSuffix)
		kind, name := classifyRulesDirFile(base+".md", data)
		dstDir := pickKindDir(kind, sources)
		translated, err := translateCopilotInstruction(name, data)
		if err != nil {
			return fmt.Errorf("translate %s: %w", rel, err)
		}
		out := filepath.Join(im.importSourcePath(root, dstDir), scopeDir(rel), name+".md")
		if err := im.ImportMkdirAll(filepath.Dir(out)); err != nil {
			return fmt.Errorf("%s: %w", filepath.Dir(out), err)
		}
		if err := im.importWriteSpecMarkdown(out, translated, 0o644, flattenedKindFields(kind)); err != nil {
			return fmt.Errorf("write %s: %w", out, err)
		}
		switch kind {
		case "agents":
			c.agents++
		case "skills":
			c.skills++
		default:
			c.rules++
		}
		return nil
	})
	if errors.Is(walkErr, fs.ErrNotExist) {
		return copilotCounts{}, nil
	}
	if walkErr != nil {
		return c, walkErr
	}
	return c, nil
}

// translateCopilotInstruction rewrites a Copilot `.instructions.md`
// file as an agnostic rule. `applyTo:` becomes `globs:` (the catch-all
// `**` is dropped), and a file without it, loaded on demand, gets
// `alwaysApply: false`. A `name:` field is injected from the filename when
// absent. A leading single-line italic paragraph (the form the emitter
// writes for `description:`) is lifted out of the body into the
// `description:` frontmatter so a round-trip is loss-free.
func translateCopilotInstruction(name string, data []byte) ([]byte, error) {
	data = []byte(header.Strip(string(data)))
	meta, body := textedit.SplitMdcFrontmatter(data)
	if _, ok := meta["name"]; !ok {
		meta["name"] = name
	}
	if applyTo, ok := meta["applyTo"].(string); ok {
		delete(meta, "applyTo")
		if applyTo != "" && applyTo != "**" {
			if _, exists := meta["globs"]; !exists {
				meta["globs"] = applyTo
			}
		}
	} else if _, exists := meta["alwaysApply"]; !exists {
		// No applyTo: VS Code attaches the file only on demand, when its
		// description matches the task. alwaysApply: false keeps that.
		meta["alwaysApply"] = false
	}
	if desc, stripped, ok := extractLeadingItalic(body); ok {
		if _, exists := meta["description"]; !exists {
			meta["description"] = desc
		}
		body = stripped
	}
	var fm strings.Builder
	enc := yaml.NewEncoder(&fm)
	enc.SetIndent(2)
	if err := enc.Encode(meta); err != nil {
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close encoder: %w", err)
	}
	var out strings.Builder
	out.WriteString("---\n")
	out.WriteString(fm.String())
	out.WriteString("---\n\n")
	out.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		out.WriteString("\n")
	}
	return []byte(out.String()), nil
}

// importCopilotChatmodes reads `.github/chatmodes/*.chatmode.md` and
// writes one agent spec per chatmode into dstDir.
func (im Importer) importCopilotChatmodes(root, dstDir string) (int, error) {
	src := filepath.Join(root, copilotChatmodesDir)
	entries, err := os.ReadDir(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), copilotChatmodeSuffix) {
			continue
		}
		full := filepath.Join(src, e.Name())
		data, err := im.readRegular(full)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", full, err)
		}
		name := strings.TrimSuffix(e.Name(), copilotChatmodeSuffix)
		data = []byte(header.Strip(string(data)))
		meta, body := textedit.SplitMdcFrontmatter(data)
		if _, ok := meta["name"]; !ok {
			meta["name"] = name
		}
		translated, err := writeFrontmatter(meta, body)
		if err != nil {
			return count, fmt.Errorf("translate %s: %w", e.Name(), err)
		}
		out := filepath.Join(dstDir, name+".md")
		if err := im.importWriteSpecMarkdown(out, translated, 0o644, copilotAgentFields); err != nil {
			return count, fmt.Errorf("write %s: %w", out, err)
		}
		count++
	}
	return count, nil
}

// writeFrontmatter re-marshals meta + body as a markdown file with
// `---` frontmatter delimiters. Generic helper for translated specs
// where keys are not known up front.
func writeFrontmatter(meta map[string]any, body string) ([]byte, error) {
	var fm strings.Builder
	enc := yaml.NewEncoder(&fm)
	enc.SetIndent(2)
	if err := enc.Encode(meta); err != nil {
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close encoder: %w", err)
	}
	var out strings.Builder
	out.WriteString("---\n")
	out.WriteString(fm.String())
	out.WriteString("---\n\n")
	out.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		out.WriteString("\n")
	}
	return []byte(out.String()), nil
}

// importCopilotMCP converts each file's references before combining the servers.
// The root CLI file wins CLI ties. VS Code retains priority over either CLI file.
// Only disabled names without project servers stay in settings.
func (im Importer) importCopilotMCP(root, dstDir string, settings map[string]any) (int, error) {
	vscode, err := im.ReadJSONMapAt(filepath.Join(root, CopilotMCPFile), "servers")
	if err != nil {
		return 0, err
	}
	servers := map[string]any{}
	readCLI := mcpRefReader("copilot")
	for _, rel := range []string{copilotCLIMCPFile, copilotRootMCPFile} {
		path := filepath.Join(root, rel)
		if !projectfs.RegularFileInsideWithAccess(root, path, im.Files) {
			continue
		}
		cli, err := im.readCopilotCLIMCP(path)
		if err != nil {
			return 0, err
		}
		for name, raw := range cli {
			if _, shadowed := vscode[name]; shadowed {
				continue
			}
			server, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			readCLI(server)
			servers[name] = raw
		}
	}
	for name, raw := range vscode {
		if server, ok := raw.(map[string]any); ok {
			copilot.ReadVSCodeMCPEnvRefs(server)
			servers[name] = server
		}
	}
	if len(servers) == 0 {
		return 0, nil
	}
	var unmatched []any
	for _, name := range jsonvalue.StringSlice(settings["disabledMcpServers"]) {
		if server, ok := servers[name].(map[string]any); ok {
			server["disabled"] = true
		} else {
			unmatched = append(unmatched, name)
		}
	}
	if len(unmatched) == 0 {
		delete(settings, "disabledMcpServers")
	} else {
		settings["disabledMcpServers"] = unmatched
	}
	return im.writeMCPYAMLsReading("copilot", servers, dstDir, func(map[string]any) {})
}

func (im Importer) noteUncapturedCopilotServers(owner string, existing, native any) {
	covered := jsonvalue.StringSlice(existing)
	for _, name := range jsonvalue.StringSlice(native) {
		if !slices.Contains(covered, name) {
			im.output().Summaryf("  ! Copilot import did not capture %q. Add it to x-copilot.disabledMcpServers in %s.\n", name, filepath.ToSlash(owner))
		}
	}
}

func (im Importer) readCopilotCLIMCP(path string) (map[string]any, error) {
	data, found, err := im.ReadNativeJSONBytes(path, false)
	if err != nil || !found {
		return nil, err
	}
	var servers map[string]any
	if err := json.Unmarshal(data, &servers); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if wrapped, ok := servers["mcpServers"].(map[string]any); ok {
		_, command := wrapped["command"].(string)
		_, url := wrapped["url"].(string)
		if !command && !url {
			servers = wrapped
		}
	}
	return im.importableMCPServers(path, "mcpServers", data, servers)
}
