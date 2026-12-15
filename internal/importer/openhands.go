package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/openhands"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const (
	openhandsMainFile          = "AGENTS.md"
	openhandsAgentsDir         = ".agents/agents"
	openhandsFallbackAgentsDir = openhands.FallbackAgentsDir
	// openhandsSkillsDir is the location OpenHands recommends; the two
	// legacy trees "remain supported", and ".agents/skills/ takes
	// precedence over the legacy directories"
	// (docs.openhands.dev/overview/skills).
	openhandsSkillsDir     = ".agents/skills"
	openhandsHooksFile     = ".openhands/hooks.json"
	openhandsSetupFile     = ".openhands/setup.sh"
	openhandsMCPFile       = "config.toml"
	openhandsSetupSpecName = "openhands-setup"
	openhandsNativeMetaKey = "x-openhands"
)

// openhandsLegacySkillDirs follow openhandsSkillsDir in precedence
// order.
var openhandsLegacySkillDirs = []string{".openhands/skills", ".openhands/microagents"}

// openhandsLegacyKeys are microagent frontmatter keys from before
// Agent Skills. OpenHands infers the same behavior from `triggers` and
// `paths` today, so they carry nothing a spec needs.
var openhandsLegacyKeys = map[string]bool{"name": true, "type": true, "version": true, "agent": true}

// ImportFromOpenhands reads an existing OpenHands project and writes
// specs into the configured source directories, reversing the
// openhands emit:
//
//   - `AGENTS.md` carries always-on rules inlined in a sentinel-marked
//     block; each `### <name>` child becomes a rule, and the file
//     mirrors to `.agnostic-ai/AGNOSTIC_AI.md`.
//   - `.agents/skills/<name>/SKILL.md` becomes a skill, or a rule when
//     its frontmatter has `paths` (a path-triggered rule). The legacy
//     `.openhands/skills/` and `.openhands/microagents/` trees follow,
//     and a flat `<name>.md` in any of the three becomes a rule, or a
//     keyword skill when it carries `triggers`.
//   - `.agents/agents/*.md` and `.openhands/agents/*.md` become agents.
//   - `.openhands/hooks.json` becomes hook specs, in either the native
//     snake_case layout or the Claude-compatible one sync writes.
//   - `config.toml` `[mcp]` becomes MCP specs. Sync no longer writes
//     that file, which only legacy OpenHands (V0) reads.
//   - `.openhands/setup.sh` becomes one environment spec.
//
// Lossy fields: an `[mcp]` sse or shttp entry has no name, so import
// derives one from its URL host; a rule's source-layout scope comes
// back as the `paths` glob it was widened to.
func (im Importer) ImportFromOpenhands(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Hooks, src.MCPs, src.Environments); err != nil {
		return err
	}
	rules, err := im.sliceEntryPointRules(root, openhandsMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	skillRules, skills, err := im.importOpenhandsSkillTrees(root, src)
	if err != nil {
		return err
	}
	agents, err := im.importOpenhandsProjectAgents(root, im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	hooks, err := im.importOpenhandsHooks(filepath.Join(root, openhandsHooksFile), im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	mcps, err := im.importOpenhandsMCP(filepath.Join(root, openhandsMCPFile), im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	envs, err := im.importOpenhandsSetup(filepath.Join(root, openhandsSetupFile), im.importSourcePath(root, src.Environments))
	if err != nil {
		return err
	}
	if _, err := im.MirrorMainFile(root, openhandsMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules + skillRules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindHook: hooks, spec.KindMCP: mcps, spec.KindEnvironment: envs}, "")
	return nil
}

// importOpenhandsSkillTrees walks the three skill directories in
// precedence order. A name taken by an earlier directory is skipped in
// later ones, whatever kind it imported as.
func (im Importer) importOpenhandsSkillTrees(root string, src config.Sources) (rules, skills int, err error) {
	seen := map[string]bool{}
	seenRules := map[string]bool{}
	for _, dir := range append([]string{openhandsSkillsDir}, openhandsLegacySkillDirs...) {
		r, s, err := im.importOpenhandsSkillDir(filepath.Join(root, filepath.FromSlash(dir)), root, src, seen, seenRules)
		if err != nil {
			return rules, skills, err
		}
		rules += r
		skills += s
	}
	return rules, skills, nil
}

// importOpenhandsSkillDir imports one skill directory. Flat files and
// path-triggered skill folders are classified first; the remaining
// folders then copy as ordinary skills.
func (im Importer) importOpenhandsSkillDir(dir, root string, src config.Sources, seen, seenRules map[string]bool) (rules, skills int, err error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("read %s: %w", dir, err)
	}
	for _, e := range entries {
		name, file := strings.TrimSuffix(e.Name(), ".md"), filepath.Join(dir, e.Name())
		if e.IsDir() {
			name, file = e.Name(), filepath.Join(dir, e.Name(), "SKILL.md")
		} else if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if e.IsDir() && seen[name] {
			continue
		}
		data, err := im.readRegular(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return rules, skills, fmt.Errorf("read %s: %w", file, err)
		}
		meta, body := textedit.SplitMdcFrontmatter([]byte(header.Strip(string(data))))
		kind := openhandsSkillKind(meta, e.IsDir())
		nativeName := name
		if !e.IsDir() && kind == "rule" && len(openhandsPaths(meta["paths"])) > 0 {
			declaredName, _ := meta["name"].(string)
			if sourceName, ok := openhands.PathRuleSourceName(name, declaredName); ok {
				name, nativeName = sourceName, declaredName
			}
		}
		if seen[nativeName] {
			continue
		}
		switch kind {
		case "skill":
			continue // copied with its assets below
		case "rule":
			if seenRules[name] {
				continue
			}
			err = im.writeOpenhandsRule(filepath.Join(im.importSourcePath(root, src.Rules), name+".md"), name, meta, body)
			seenRules[name] = true
			rules++
		default:
			// `triggers` has no portable spelling, so it stays under
			// x-openhands with any other native key.
			err = im.writeOpenhandsSpec(filepath.Join(im.importSourcePath(root, src.Skills), name, "SKILL.md"), openhandsSpecMeta(name, meta), body)
			skills++
		}
		if err != nil {
			return rules, skills, err
		}
		seen[nativeName] = true
	}
	n, err := im.importSkillFoldersWith(root, dir, im.importSourcePath(root, src.Skills), skillFolderImportOpts{SkipNames: seen, TransformSkill: moveOpenhandsTriggers, Fields: &openhandsSkillFields})
	return rules, skills + n, err
}

// moveOpenhandsTriggers keeps a folder skill's `triggers` under
// x-openhands, where the emitter writes it back; the key has no
// portable spelling and the plain copy would drop it on the next sync.
func moveOpenhandsTriggers(data []byte) ([]byte, error) {
	meta, body := textedit.SplitMdcFrontmatter(data)
	triggers, ok := meta["triggers"]
	if !ok {
		return data, nil
	}
	delete(meta, "triggers")
	native, _ := meta[openhandsNativeMetaKey].(map[string]any)
	if native == nil {
		native = map[string]any{}
	}
	native["triggers"] = triggers
	meta[openhandsNativeMetaKey] = native
	return skillMarkdownOf(meta, body)
}

// openhandsSkillKind classifies one skill file the way OpenHands loads
// it: `paths` makes a path-triggered rule and wins over `triggers`
// (docs.openhands.dev/overview/skills/path); a folder is otherwise an
// Agent Skill; a flat file with `triggers` is a keyword skill; and "a
// legacy `.md` skill without a trigger is always loaded in full"
// (docs.openhands.dev/overview/skills), which is a rule.
func openhandsSkillKind(meta map[string]any, folder bool) string {
	switch {
	case len(openhandsPaths(meta["paths"])) > 0:
		return "rule"
	case folder:
		return "skill"
	case meta["triggers"] != nil:
		return "keyword"
	default:
		return "rule"
	}
}

// openhandsPaths normalizes `paths`, which OpenHands accepts as a YAML
// list or a comma-separated string.
func openhandsPaths(v any) []string {
	var raw []string
	if s, ok := v.(string); ok {
		raw = strings.Split(s, ",")
	} else {
		raw = jsonvalue.StringSlice(v)
	}
	var out []string
	for _, p := range raw {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// openhandsSpecMeta splits native frontmatter into the spec's own keys
// and the rest, which lands under x-openhands so the emitter writes it
// back. Legacy microagent keys and the named portable keys drop out.
func openhandsSpecMeta(name string, meta map[string]any, portable ...string) map[string]any {
	out := map[string]any{"name": name}
	if desc, _ := meta["description"].(string); desc != "" {
		out["description"] = desc
	}
	native := map[string]any{}
	for k, v := range meta {
		if k == "description" || openhandsLegacyKeys[k] || slices.Contains(portable, k) {
			continue
		}
		native[k] = v
	}
	if len(native) > 0 {
		out[openhandsNativeMetaKey] = native
	}
	return out
}

// writeOpenhandsRule writes a rule spec. A path-triggered rule keeps its
// globs as `paths` and its other native keys under x-openhands, which
// the emitter merges back into the Markdown file. An always-on rule reaches
// OpenHands through AGENTS.md, which has no frontmatter, so its native
// keys are dropped.
func (im Importer) writeOpenhandsRule(path, name string, meta map[string]any, body string) error {
	doc := openhandsSpecMeta(name, meta, "paths")
	if paths := openhandsPaths(meta["paths"]); len(paths) > 0 {
		doc["paths"] = paths
	} else {
		delete(doc, openhandsNativeMetaKey)
	}
	return im.writeOpenhandsSpec(path, doc, body)
}

func (im Importer) writeOpenhandsSpec(path string, meta map[string]any, body string) error {
	out, err := writeFrontmatter(meta, strings.TrimSpace(body))
	if err != nil {
		return fmt.Errorf("render %s: %w", path, err)
	}
	if err := im.ImportMkdirAll(filepath.Dir(path)); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(path), err)
	}
	if err := im.ImportWriteFile(path, out, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// importOpenhandsHooks preserves handler order inside each matcher. A run
// of commands with the same timeout and async value shares a spec.
func (im Importer) importOpenhandsHooks(src, dstDir string) (int, error) {
	byEvent, err := readEventKeyedHooks[openhands.HookGroup](im, src)
	if err != nil {
		return 0, err
	}
	var runs []openhandsHookRun
	for _, key := range sortedHookEvents(byEvent) {
		event := PascalHookEvent(key)
		for groupIndex, group := range byEvent[key] {
			remaining := group.Hooks
			for runIndex := 0; len(remaining) > 0; runIndex++ {
				prefix := fmt.Sprintf("openhands-%09d-%09d-", groupIndex, runIndex)
				run, rest := nextOpenhandsHookRun(event, group.Matcher, prefix, remaining)
				runs = append(runs, run)
				remaining = rest
			}
		}
	}
	otherOwners := im.openhandsHookOwners(dstDir, runs)
	count := 0
	for _, run := range runs {
		written, err := im.importOpenhandsHookRun(dstDir, run, otherOwners)
		if err != nil {
			return count, fmt.Errorf("%s: %w", src, err)
		}
		count += written
	}
	return count, nil
}

type openhandsHookRun struct {
	event, matcher, prefix, salt string
	first                        openhands.HookEntry
	timeout                      int
	commands, names              []string
	existing, namesChanged       bool
}

func nextOpenhandsHookRun(event, matcher, prefix string, handlers []openhands.HookEntry) (openhandsHookRun, []openhands.HookEntry) {
	run := openhandsHookRun{event: event, matcher: matcher, prefix: prefix, first: handlers[0]}
	if run.first.IsModel() {
		return run, handlers[1:]
	}
	if run.first.Timeout != nil {
		run.timeout = *run.first.Timeout
	}
	run.salt = fmt.Sprintf("timeout=%d async=%t", run.timeout, run.first.Async)
	for len(handlers) > 0 {
		h := handlers[0]
		timeout := 0
		if h.Timeout != nil {
			timeout = *h.Timeout
		}
		if h.IsModel() || timeout != run.timeout || h.Async != run.first.Async {
			break
		}
		handlers = handlers[1:]
		if command := groupedHookCommand("openhands", h.Type, h.Command); command != "" {
			run.commands = append(run.commands, command)
			run.names = append(run.names, h.Name)
		}
	}
	return run, handlers
}

// The shared guard matches by command alone. Separate runs can use the same command.
func (im Importer) openhandsHookOwners(dst string, runs []openhandsHookRun) *hookOwners {
	guard := im.GuardScope().Local
	if guard == nil {
		return nil
	}
	byName := map[string]*openhandsHookRun{}
	for i := range runs {
		r := &runs[i]
		if len(r.commands) > 0 {
			name := r.prefix + HookSpecName(r.event, r.matcher, append(r.commands, r.salt))
			byName[name] = r
		}
	}
	var others []spec.Entry
	for _, e := range guard.sharedHooks.entries {
		r := byName[e.Name]
		if r == nil || filepath.Clean(im.ImportPreviewSourcePath(e.Path)) != filepath.Join(dst, e.Name+".yaml") || !r.matches(e) {
			others = append(others, e)
			continue
		}
		r.existing = true
		native, _ := e.Meta[openhandsNativeMetaKey].(map[string]any)
		name, _ := native["name"].(string)
		names := jsonvalue.StringSlice(native["names"])
		if len(names) != 0 {
			r.namesChanged = !slices.Equal(names, r.names)
		} else {
			r.namesChanged = slices.ContainsFunc(r.names, func(n string) bool { return n != name })
		}
	}
	return newHookOwners(others, guard.cfg)
}

func (r openhandsHookRun) matches(e spec.Entry) bool {
	h, reason := e.NativeHook("openhands")
	timeout, _ := h.Meta["timeout"].(int)
	async, _ := h.Meta["async"].(bool)
	return reason == "" && h.Meta["target"] == "openhands" && h.Meta["event"] == r.event &&
		hookMatcher(h.Meta) == r.matcher && timeout == r.timeout && async == r.first.Async &&
		slices.Equal(hookCommands(h.Meta), r.commands)
}

func (im Importer) importOpenhandsHookRun(dst string, run openhandsHookRun, otherOwners *hookOwners) (int, error) {
	if run.first.IsModel() {
		if err := im.writeOpenhandsModelHook(dst, run.event, run.matcher, run.prefix, run.first); err != nil {
			return 0, err
		}
		return 1, nil
	}
	guard := im.GuardScope().Local
	if guard != nil && (!run.existing || run.namesChanged) {
		shared := guard.sharedHooks
		defer func() { guard.sharedHooks = shared }()
		guard.sharedHooks = otherOwners
	}
	var commands, names []string
	for i, command := range run.commands {
		if guard.dropsHookCommand("openhands", run.event, run.matcher, command) {
			if run.existing {
				// A partial group would get a new filename and duplicate the old commands.
				return 0, nil
			}
			continue
		}
		name := run.names[i]
		if preview.CredentialDetected(name) || ClaudeWebhookURL(name) {
			return 0, errors.New("openhands command hook name holds a literal credential, replace it before import")
		}
		commands = append(commands, command)
		names = append(names, name)
	}
	extra := map[string]any{}
	if run.first.Async {
		extra["async"] = true
	}
	if slices.ContainsFunc(names, func(name string) bool { return name != names[0] }) {
		extra[openhandsNativeMetaKey] = map[string]any{"names": names}
	} else if len(names) > 0 && names[0] != "" {
		extra[openhandsNativeMetaKey] = map[string]any{"name": names[0]}
	}
	return im.writeGroupedHookCommands(dst, "openhands", run.event, run.matcher, run.prefix, run.salt, commands, run.timeout, extra)
}

func (im Importer) writeOpenhandsModelHook(dst, event, matcher, prefix string, h openhands.HookEntry) error {
	if err := h.ValidateModel(); err != nil {
		return err
	}
	for _, field := range []struct{ key, value string }{{"name", h.Name}, {"prompt", h.Prompt}, {"system_prompt", h.SystemPrompt}} {
		if preview.CredentialDetected(field.value) || ClaudeWebhookURL(field.value) {
			return fmt.Errorf("openhands %s hook %s holds a literal credential, replace it before import", h.Type, field.key)
		}
	}
	name := prefix + HookSpecName(event, matcher, []string{h.Type})
	native := map[string]any{"type": h.Type}
	for key, value := range map[string]string{"name": h.Name, "prompt": h.Prompt, "system_prompt": h.SystemPrompt} {
		if value != "" {
			native[key] = value
		}
	}
	if len(h.Tools) > 0 {
		native["tools"] = h.Tools
	}
	if h.MaxIterations != nil {
		native["max_iterations"] = *h.MaxIterations
	}
	doc := map[string]any{
		"name": name, "event": event, "matcher": matcher, "target": "openhands", openhandsNativeMetaKey: native,
	}
	if h.Timeout != nil {
		doc["timeout"] = *h.Timeout
	}
	return im.WriteHookSpecFile(dst, name, doc)
}

// PascalHookEvent turns `pre_tool_use` into `PreToolUse`. A key already
// in PascalCase passes through.
func PascalHookEvent(key string) string {
	var sb strings.Builder
	for _, part := range strings.Split(key, "_") {
		if part == "" {
			continue
		}
		sb.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return sb.String()
}

// importOpenhandsMCP reads the `[mcp]` table of `config.toml` and writes
// one MCP spec per server. Other tables in the file are not ours to
// read. A stdio server carries its own `name`; an sse or shttp element
// is a URL string or a `{ url, api_key, timeout, auth }` table with no name,
// so the name comes from the URL host.
func (im Importer) importOpenhandsMCP(src, dstDir string) (int, error) {
	data, err := im.readRegular(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	var doc struct {
		MCP struct {
			Stdio []map[string]any `toml:"stdio_servers"`
			SSE   []any            `toml:"sse_servers"`
			SHTTP []any            `toml:"shttp_servers"`
		} `toml:"mcp"`
	}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return 0, fmt.Errorf("parse %s: %w", src, err)
	}
	servers := map[string]any{}
	for _, s := range doc.MCP.Stdio {
		name, _ := s["name"].(string)
		if name == "" {
			continue
		}
		entry := map[string]any{}
		for k, v := range s {
			if k != "name" {
				entry[k] = v
			}
		}
		servers[name] = entry
	}
	for _, bucket := range []struct {
		transport string
		elements  []any
	}{{"sse", doc.MCP.SSE}, {"http", doc.MCP.SHTTP}} {
		for _, el := range bucket.elements {
			entry := openhandsRemoteEntry(el)
			rawURL, _ := entry["url"].(string)
			if rawURL == "" {
				continue
			}
			entry["type"] = bucket.transport
			servers[uniqueMCPName(servers, mcpNameFromURL(rawURL))] = entry
		}
	}
	return im.writeMCPYAMLs("openhands", servers, dstDir)
}

// openhandsRemoteEntry reads one sse/shttp element in either documented
// form.
func openhandsRemoteEntry(el any) map[string]any {
	switch v := el.(type) {
	case string:
		return map[string]any{"url": v}
	case map[string]any:
		entry := map[string]any{}
		maps.Copy(entry, v)
		return entry
	}
	return map[string]any{}
}

// mcpNameFromURL derives a server name from a URL host:
// `https://docs.example.test/sse` becomes `docs-example-test`.
func mcpNameFromURL(rawURL string) string {
	host := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	name := strings.Trim(strings.NewReplacer(".", "-", "/", "-", ":", "-").Replace(host), "-")
	if name == "" {
		return "remote"
	}
	return name
}

// uniqueMCPName suffixes name with -2, -3, ... until servers has no
// entry by that name.
func uniqueMCPName(servers map[string]any, name string) string {
	if _, taken := servers[name]; !taken {
		return name
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", name, i)
		if _, taken := servers[candidate]; !taken {
			return candidate
		}
	}
}

// importOpenhandsSetup reads `.openhands/setup.sh` into one environment
// spec whose `install` is the script body. The shebang and provenance
// header are dropped because sync writes both back.
func (im Importer) importOpenhandsSetup(src, dstDir string) (int, error) {
	data, err := im.readRegular(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	script := string(data)
	if strings.HasPrefix(script, "#!") {
		_, script, _ = strings.Cut(script, "\n")
	}
	install := strings.TrimSpace(header.Strip(strings.TrimLeft(script, "\n")))
	if install == "" {
		return 0, nil
	}
	raw, err := yaml.Marshal(map[string]any{"name": openhandsSetupSpecName, "install": install + "\n"})
	if err != nil {
		return 0, fmt.Errorf("marshal %s: %w", src, err)
	}
	dst := filepath.Join(dstDir, openhandsSetupSpecName+".yaml")
	if err := im.ImportWriteFile(dst, raw, 0o644); err != nil {
		return 0, fmt.Errorf("write %s: %w", dst, err)
	}
	return 1, nil
}
