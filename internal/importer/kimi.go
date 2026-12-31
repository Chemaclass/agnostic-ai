package importer

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kimi"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func (im Importer) ImportFromKimi(root string, src config.Sources, cfg *config.Config) error {
	o := cfg.Outputs["kimi"]
	agents, skills, mcp, main := ".kimi-code/agents", ".kimi-code/skills", ".kimi-code/mcp.json", adapters.EntryPointPath(cfg, "kimi")
	if o.AgentsDir != "" {
		agents = o.AgentsDir
	}
	if o.SkillsDir != "" {
		skills = o.SkillsDir
	}
	if o.MCPFile != "" {
		mcp = o.MCPFile
	}
	if o.File != "" {
		main = o.File
	}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs, src.Hooks, src.Settings); err != nil {
		return err
	}
	if err := im.importKimiAgents(root, filepath.Join(root, agents), im.importSourcePath(root, src.Agents)); err != nil {
		return err
	}
	fields := fieldsOf("name", "description", "disable-model-invocation", "x-kimi")
	seen := map[string]bool{}
	var alternate bool
	skipSkill := func(path string, data []byte) bool {
		_, _, meta := textedit.ClaudeFrontmatter(strings.ReplaceAll(header.Strip(string(data)), "\r\n", "\n"))
		name, _ := meta["name"].(string)
		name = strings.TrimSpace(name)
		if alternate && seen[name] {
			rel, _ := filepath.Rel(root, path)
			im.output().Summaryf("  ! skipped %s: another imported skill already provides %q\n", filepath.ToSlash(rel), name)
			return true
		}
		if name != "" {
			seen[name] = true
		}
		return false
	}
	transform := func(data []byte) ([]byte, error) {
		return im.normalizeKimiMarkdown("skill", data, "")
	}
	skillDirs := []string{skills}
	if o.SkillsDir == "" {
		skillDirs = append(skillDirs, ".agents/skills")
	}
	for i, dir := range skillDirs {
		alternate = i > 0
		if alternate {
			if err := im.noteKimiSkillCollisions(root, skills, dir, seen); err != nil {
				return err
			}
		}
		if _, err := im.importSkillFoldersWith(root, filepath.Join(root, dir), im.importSourcePath(root, src.Skills), skillFolderImportOpts{Fields: &fields, TransformSkill: transform, SkipNames: seen, SkipSkill: skipSkill}); err != nil {
			return err
		}
		if err := im.importKimiFlatSkills(root, dir, im.importSourcePath(root, src.Skills), fields, seen, alternate); err != nil {
			return err
		}
	}
	servers, err := im.ReadJSONMapAt(filepath.Join(root, mcp), "mcpServers")
	if err != nil {
		return err
	}
	if o.RootMCPFile != "" {
		other, err := im.ReadJSONMapAt(filepath.Join(root, o.RootMCPFile), "mcpServers")
		if err != nil {
			return err
		}
		for n, v := range other {
			if _, ok := servers[n]; !ok {
				if servers == nil {
					servers = map[string]any{}
				}
				servers[n] = v
			}
		}
	}
	for name, raw := range servers {
		server, _ := raw.(map[string]any)
		if err := kimi.ValidateMCPExecutor(server); err != nil {
			return fmt.Errorf("import Kimi MCP %s: %w", name, err)
		}
		if err := guardKimiCredentials("Kimi MCP "+name, server); err != nil {
			return err
		}
	}
	NormalizeImportedMCP("kimi", servers)
	if _, err := im.WriteMCPSpecs(servers, im.importSourcePath(root, src.MCPs)); err != nil {
		return err
	}
	if o.ConfFile != "" {
		doc, err := im.ReadVibeTOML(filepath.Join(root, o.ConfFile))
		if err != nil {
			return err
		}
		if err := guardKimiCredentials(o.ConfFile, doc); err != nil {
			return err
		}
		records, err := textedit.NativeTOMLRecords(o.ConfFile, "hooks", doc["hooks"])
		if err != nil {
			return err
		}
		if err := im.ImportKimiHooks(o.ConfFile, records, im.importSourcePath(root, src.Hooks)); err != nil {
			return err
		}
		delete(doc, "hooks")
		if len(doc) > 0 {
			if err := im.writeSettingsSpec(im.importSourcePath(root, src.Settings), "kimi.yaml", map[string]any{"x-kimi": doc}); err != nil {
				return err
			}
		}
	}
	if err := im.importKimiProjectInstructions(root, main, src.Rules); err != nil {
		return err
	}
	return im.captureHookScripts(root, "kimi")
}

func (im Importer) importKimiProjectInstructions(root, main, rules string) error {
	if data, err := im.readKimiInstructions(root, filepath.Join(root, main)); err == nil {
		if _, err := im.mirrorBody(root, main, header.Strip(adapters.StripGeneratedAppendices(string(data)))); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return projectfs.ReadError(main, err)
	}
	tree := im.importTreeFor(root)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor" || tree.skipsDir(rel)) {
			return fs.SkipDir
		}
		doc := ".kimi-code/AGENTS.md"
		if filepath.Clean(main) == "AGENTS.md" {
			doc = "AGENTS.md"
		}
		native := filepath.Join(path, filepath.FromSlash(doc))
		if path == root {
			native = filepath.Join(root, main)
		}
		data, err := im.readKimiInstructions(root, native)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", native, err)
		}
		body := header.Strip(adapters.StripLocalInstructions(string(data)))
		if path == root {
			body = reduceToGeneratedRules(body)
			if !strings.Contains(string(data), adapters.RulesStartMarker) {
				return nil
			}
		}
		scope := ""
		if rel != "." {
			scope = rel
		}
		if strings.Contains(string(data), adapters.RulesStartMarker) {
			for _, r := range generatedBlockRules(body) {
				if err := im.writeKimiRuleSection(im.importSourcePath(root, rules), r, scope); err != nil {
					return err
				}
			}
			if name, _, text, ok := singleGeneratedRule(body); ok {
				return im.writeKimiRule(im.importSourcePath(root, rules), name, text, scope)
			}
			return nil
		}
		return im.writeKimiRule(im.importSourcePath(root, rules), "kimi-"+slugify(rel), body, scope)
	})
	if err != nil {
		return fmt.Errorf("import Kimi instructions: %w", err)
	}
	return nil
}

func (im Importer) noteKimiSkillCollisions(root, first, second string, seen map[string]bool) error {
	entries, err := os.ReadDir(filepath.Join(root, second))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", second, err)
	}
	if len(seen) == 0 || len(entries) == 0 {
		return nil
	}
	outputs := ledger.ReadStateFileWithAccess(root, im.Files).OutputSums
	for _, entry := range entries {
		name := entry.Name()
		candidate := filepath.Join(second, name, "SKILL.md")
		if !entry.IsDir() && filepath.Ext(name) == ".md" {
			candidate = filepath.Join(second, name)
			name = strings.TrimSuffix(name, ".md")
		}
		path := filepath.Join(root, candidate)
		if !seen[name] || !projectfs.RegularFileInsideWithAccess(root, path, im.Files) {
			continue
		}
		if im.unchangedKimiSkill(root, candidate, outputs) {
			continue
		}
		im.output().Summaryf("  ! skipped %s: a skill of the same name was kept from %s\n", filepath.ToSlash(candidate), filepath.ToSlash(filepath.Join(first, name)))
	}
	return nil
}

func (im Importer) unchangedKimiSkill(root, candidate string, outputs map[string]string) bool {
	matches := func(rel string) bool {
		sum := ledgerSum(outputs, rel)
		if sum == "" {
			return false
		}
		data, err := im.readRegular(filepath.Join(root, rel))
		return err == nil && adapters.MatchesSum(data, sum)
	}
	if !matches(candidate) {
		return false
	}
	if filepath.Base(candidate) != "SKILL.md" {
		return true
	}
	start := filepath.Join(root, filepath.Dir(candidate))
	if im.Files.ReadsAsLink(start) {
		return false
	}
	unchanged := true
	err := filepath.WalkDir(start, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != start && leftOutOfImport(entry.Name(), entry.IsDir()) {
			return skipLeftOut(entry.IsDir())
		}
		if !entry.Type().IsRegular() || im.Files.ReadsAsLink(path) || im.isSyncBackup(path) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel != candidate && !matches(rel) {
			unchanged = false
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && unchanged
}

// importKimiFlatSkills imports each flat <name>.md skill in the skills
// directory whose name is not in seen, and records the names it imports.
func (im Importer) importKimiFlatSkills(root, skills, dst string, fields specFields, seen map[string]bool, alternate bool) error {
	flat, err := os.ReadDir(filepath.Join(root, skills))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read %s: %w", skills, err)
	}
	for _, f := range flat {
		if f.IsDir() || filepath.Ext(f.Name()) != ".md" {
			continue
		}
		name := strings.TrimSuffix(f.Name(), ".md")
		if seen[name] {
			continue
		}
		path := filepath.Join(root, skills, f.Name())
		if !projectfs.RegularFileInsideWithAccess(root, path, im.Files) {
			return fmt.Errorf("%s: skill must be a regular file inside the project", path)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		data, err = im.normalizeKimiMarkdown("skill", data, name)
		if err != nil {
			return err
		}
		meta, _, _ := markdownSpecFrontmatter(data)
		semanticName, _ := meta["name"].(string)
		if seen[semanticName] {
			if alternate {
				im.output().Summaryf("  ! skipped %s: another skills directory already provides %q\n", filepath.ToSlash(filepath.Join(skills, f.Name())), semanticName)
			}
			continue
		}
		seen[semanticName] = true
		dstPath := filepath.Join(dst, name+".md")
		if err := im.importWriteSpecMarkdown(dstPath, data, 0o644, fields); err != nil {
			return fmt.Errorf("write %s: %w", dstPath, err)
		}
	}
	return nil
}
func (im Importer) writeKimiRule(dst, name, body, scope string) error {
	return im.writeKimiRuleSection(dst, mergedH3Child{slug: name, body: body}, scope)
}

func (im Importer) writeKimiRuleSection(dst string, rule mergedH3Child, scope string) error {
	meta := map[string]any{"name": rule.slug}
	if rule.description != "" {
		meta["description"] = rule.description
	}
	if scope != "" {
		meta["scope"] = scope
	} else if len(rule.globs) != 0 {
		meta["globs"] = rule.globs
	}
	data, err := writeFrontmatter(meta, strings.TrimSpace(rule.body))
	if err != nil {
		return fmt.Errorf("render Kimi rule %s: %w", rule.slug, err)
	}
	path := filepath.Join(dst, rule.slug+".md")
	if err := im.importWriteSpecMarkdown(path, data, 0o644, allSpecFields); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
func (im Importer) normalizeKimiMarkdown(kind string, data []byte, fallback string) ([]byte, error) {
	clean := strings.ReplaceAll(header.Strip(string(data)), "\r\n", "\n")
	rest, end, m := textedit.ClaudeFrontmatter(clean)
	body := clean
	if m != nil {
		body = strings.TrimSpace(rest[end+4:])
	} else {
		if kind == "agent" || fallback == "" {
			return nil, fmt.Errorf("kimi %s requires YAML frontmatter", kind)
		}
		m = map[string]any{}
	}
	if err := guardKimiCredentials("Kimi "+kind+" metadata", m); err != nil {
		return nil, err
	}
	if kind == "skill" {
		raw := maps.Clone(m)
		if node, _, ok := textedit.FrontmatterNode([]byte(clean)); ok {
			for i := 0; i+1 < len(node.Content); i += 2 {
				key := node.Content[i].Value
				normalized := key
				switch key {
				case "disable-model-invocation", "disable_model_invocation":
					normalized = "disableModelInvocation"
				case "when-to-use", "when_to_use":
					normalized = "whenToUse"
				}
				if normalized != key {
					delete(m, key)
				}
				m[normalized] = raw[key]
			}
		}
	}
	name, _ := m["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		name = fallback
	}
	if err := spec.ValidateName(spec.KindAgent, name); err != nil {
		return nil, fmt.Errorf("kimi %s: %w", kind, err)
	}
	description, _ := m["description"].(string)
	description = strings.TrimSpace(description)
	if description == "" {
		if kind == "agent" || fallback == "" {
			return nil, fmt.Errorf("kimi %s %s requires a nonempty description", kind, name)
		}
		description = "No description provided."
		for _, line := range strings.Split(body, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				runes := []rune(line)
				if len(runes) > 240 {
					line = string(runes[:239]) + "\U00002026"
				}
				description = line
				break
			}
		}
	}
	out := map[string]any{"name": name, "description": description}
	custom := maps.Clone(m)
	delete(custom, "name")
	delete(custom, "description")
	if kind == "skill" {
		for _, key := range []string{"disableModelInvocation", "disable-model-invocation", "disable_model_invocation"} {
			if v, ok := custom[key]; ok {
				out["disable-model-invocation"] = v
				delete(custom, key)
			}
		}
	} else {
		for _, key := range []string{"model", "effort", "maxTurns"} {
			if _, ok := custom[key]; ok {
				im.output().Summaryf("  ! Kimi agent %s ignores native field %s\n", name, key)
				delete(custom, key)
			}
		}
	}
	if len(custom) > 0 {
		out["x-kimi"] = custom
	}
	return writeFrontmatter(out, body)
}
func (im Importer) importKimiAgents(root, dir, dst string) error {
	if !im.dirExists(dir) {
		return nil
	}
	seen := map[string]bool{}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if d.IsDir() {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if rel != "." && (isPackagesDir(d.Name()) || strings.Count(filepath.ToSlash(rel), "/")+1 > 8) {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".md" {
			return nil
		}
		if !projectfs.RegularFileInsideWithAccess(root, path, im.Files) {
			return fmt.Errorf("%s: agent must be a regular file inside the project", path)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out, err := im.normalizeKimiMarkdown("agent", data, strings.TrimSuffix(filepath.Base(path), ".md"))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		m, _, _ := markdownSpecFrontmatter(out)
		name, _ := m["name"].(string)
		if seen[name] {
			return nil
		}
		seen[name] = true
		dstPath := filepath.Join(dst, name+".md")
		if err := im.importWriteSpecMarkdown(dstPath, out, 0o644, fieldsOf("name", "description", "tools", "x-kimi")); err != nil {
			return fmt.Errorf("write %s: %w", dstPath, err)
		}
		return nil
	})
}
func normalizeKimiMCP(server map[string]any) {
	for _, key := range []string{"command", "cwd"} {
		if v, ok := server[key].(string); ok {
			server[key] = spec.EscapeEnvRefs(v)
		}
	}
	transport, ok := server["transport"]
	if ok {
		server["type"] = transport
		delete(server, "transport")
	}
	if enabled, ok := server["enabled"].(bool); ok {
		server["disabled"] = !enabled
		delete(server, "enabled")
	}
	native := map[string]any{}
	for _, key := range []string{"executor", "environment_id", "runtime_id", "auth", "bearerTokenEnvVar", "deferred", "startupTimeoutMs", "toolTimeoutMs", "enabledTools", "disabledTools", "trustReadOnlyHint"} {
		if v, ok := server[key]; ok {
			native[key] = v
			delete(server, key)
		}
	}
	if len(native) > 0 {
		server["x-kimi"] = native
	}
}
func guardKimiCredentials(path string, doc map[string]any) error {
	field := ""
	jsonvalue.WalkStrings("", "", jsonvalue.JSONRoundTrip(doc), func(p, key, value string) {
		if field != "" {
			return
		}
		if preview.CredentialKey(key) && !preview.RefOnly(value) && preview.SecretValue(preview.DetectorText(value), false, preview.WeakCredential) || preview.CredentialDetected(value) {
			field = strings.TrimPrefix(p, ".")
		}
	})
	if field != "" {
		return fmt.Errorf("%s: %s holds a literal credential; keep it outside committed specs", path, field)
	}
	return nil
}
func (im Importer) ImportKimiHooks(path string, records []map[string]any, dst string) error {
	if len(records) == 0 {
		return nil
	}
	imported := make([]map[string]any, 0, len(records))
	for _, r := range records {
		if err := guardKimiCredentials(path, r); err != nil {
			return err
		}
		if err := kimi.ValidateHookRecord(r); err != nil {
			return fmt.Errorf("%s: import Kimi hook: %w", path, err)
		}
		meta := maps.Clone(r)
		meta["name"] = KimiHookIdentity(r)
		meta["target"] = "kimi"
		command := kimi.DeclaredHookCommand(meta["command"].(string))
		meta["command"] = strings.ReplaceAll(command, ".kimi-code/hooks/", AgnosticScriptsDir+"/")
		if err := guardKimiCredentials(path, meta); err != nil {
			return err
		}
		imported = append(imported, meta)
	}
	if err := im.ImportMkdirAll(dst); err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	for _, meta := range imported {
		if err := im.WriteHookSpecFile(dst, meta["name"].(string), meta); err != nil {
			return err
		}
	}
	return nil
}

func KimiHookIdentity(record map[string]any) string {
	canonical := maps.Clone(record)
	if command, ok := canonical["command"].(string); ok {
		canonical["command"] = kimi.DeclaredHookCommand(command)
	}
	return "kimi-" + adapters.ContentSum(string(kimiRecordJSON(canonical)))
}

func kimiRecordJSON(r map[string]any) []byte { data, _ := json.Marshal(r); return data }

func (im Importer) readKimiInstructions(root, path string) ([]byte, error) {
	data, err := im.readEntryFile(root, path)
	if err != nil {
		return nil, err
	}
	body := string(data)
	start, end := strings.Index(body, markdown.UserInstructionsStart), strings.Index(body, markdown.UserInstructionsEnd)
	if (start >= 0) != (end >= 0) || start >= 0 && end < start {
		return nil, fmt.Errorf("%s: corrupt agnostic-ai user-level instruction block", path)
	}
	if start >= 0 {
		body = body[:start] + body[end+len(markdown.UserInstructionsEnd):]
	}
	return []byte(strings.TrimSpace(body)), nil
}
