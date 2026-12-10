package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/vibe"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func readVibeTOML(path string) (map[string]any, error) {
	return importer{}.readVibeTOML(path)
}

func (im importer) readVibeTOML(path string) (map[string]any, error) {
	data, err := im.readRegular(path)
	if os.IsNotExist(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return textedit.DecodeTOMLDocument(path, data)
}
func (im importer) importFromVibe(root string, src config.Sources, cfg *config.Config) error {
	agents := ".vibe/agents"
	skills := ".vibe/skills"
	conf := ".vibe/config.toml"
	hooks := ".vibe/hooks.toml"
	mcp := ""
	mainFile := "AGENTS.md"
	rulesFile := ""
	if cfg != nil {
		o := cfg.Outputs["vibe"]
		if o.File != "" {
			mainFile = o.File
		}
		rulesFile = o.RulesFile
		if o.AgentsDir != "" {
			agents = o.AgentsDir
		}
		if o.SkillsDir != "" {
			skills = o.SkillsDir
		}
		if o.ConfFile != "" {
			conf = o.ConfFile
		}
		if o.HooksFile != "" {
			hooks = o.HooksFile
		}
		mcp = o.MCPFile
	}
	if mcp == "" {
		mcp = conf
	}
	hookPath := filepath.Join(root, hooks)
	hd, err := im.readVibeTOML(hookPath)
	if err != nil {
		return err
	}
	records, err := nativeTOMLRecords(hookPath, "hooks", hd["hooks"])
	if err != nil {
		return err
	}
	if err := validateImportedVibeHookNames(hookPath, records); err != nil {
		return err
	}
	if err := im.validateVibeMCPImport(root, cfg); err != nil {
		return err
	}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs, src.Hooks, src.Settings); err != nil {
		return err
	}
	if _, err := im.importCodexRules(root, im.importSourcePath(root, src.Rules), src, importCodexOpts{}); err != nil {
		return err
	}
	if rulesFile != "" {
		if _, err := im.importCodexRulesFile(root, im.importSourcePath(root, src.Rules), importCodexOpts{RulesFile: rulesFile}); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, agents))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read %s: %w", agents, err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		path := filepath.Join(root, agents, e.Name())
		doc, err := im.readVibeTOML(path)
		if err != nil {
			return err
		}
		if err := guardVibeCredentials(path, doc); err != nil {
			return err
		}
		name := strings.TrimSuffix(e.Name(), ".toml")
		if vibe.IsReservedAgentName(name) {
			im.output().Keptf("note: Vibe reserves the name main for hook matching and does not load %s; rename the agent before the next sync\n", filepath.ToSlash(filepath.Join(agents, e.Name())))
		}
		if vibe.IsApprovalPolicyName(name) {
			im.output().Keptf("note: Vibe reads %s as an override of the %s approval policy, not as an agent; rename the agent before the next sync\n", filepath.ToSlash(filepath.Join(agents, e.Name())), name)
		}
		body, _ := doc["instructions"].(string)
		if body == "" {
			if _, ok := doc["system_prompt_id"]; ok {
				return fmt.Errorf("%s: import requires inline instructions; copy the referenced system prompt first", path)
			}
		}
		meta := map[string]any{"name": name}
		if d, ok := doc["description"]; ok {
			meta["description"] = d
			delete(doc, "description")
		}
		if m, ok := doc["active_model"]; ok {
			meta["model"] = m
			delete(doc, "active_model")
		}
		delete(doc, "instructions")
		if len(doc) > 0 {
			meta["x-vibe"] = doc
		}
		data, err := writeFrontmatter(meta, body)
		if err != nil {
			return fmt.Errorf("render %s: %w", path, err)
		}
		dstPath := filepath.Join(im.importSourcePath(root, src.Agents), name+".md")
		if err := im.importWriteSpecMarkdown(dstPath, data, 0o644, allSpecFields); err != nil {
			return fmt.Errorf("write %s: %w", dstPath, err)
		}
	}
	if _, err := im.importSkillFoldersWith(root, filepath.Join(root, skills), im.importSourcePath(root, src.Skills), skillFolderImportOpts{Fields: &vibeSkillFields, TransformSkill: scopeVibeSkillFields}); err != nil {
		return err
	}
	doc, err := im.readVibeTOML(filepath.Join(root, conf))
	if err != nil {
		return err
	}
	if mcp != conf {
		other, err := im.readVibeTOML(filepath.Join(root, mcp))
		if err != nil {
			return err
		}
		doc["mcp_servers"] = other["mcp_servers"]
	}
	servers, err := nativeTOMLRecords(filepath.Join(root, mcp), "mcp_servers", doc["mcp_servers"])
	if err != nil {
		return err
	}
	if err := im.importVibeMCPRecords(servers, im.importSourcePath(root, src.MCPs)); err != nil {
		return err
	}
	delete(doc, "mcp_servers")
	if len(doc) > 0 {
		if err := guardVibeCredentials(filepath.Join(root, conf), doc); err != nil {
			return err
		}
		meta := map[string]any{"x-vibe": doc}
		if m, ok := doc["active_model"].(string); ok && m != "" {
			meta["model"] = targetModel("vibe", m)
			delete(doc, "active_model")
		}
		if err := im.writeSettingsSpec(im.importSourcePath(root, src.Settings), "vibe.yaml", meta); err != nil {
			return err
		}
	}

	for _, r := range records {
		name, _ := r["name"].(string)
		if name == "" {
			return fmt.Errorf("%s: hook requires name", hooks)
		}
		meta := map[string]any{"name": name, "target": "vibe", "event": r["type"], "command": strings.ReplaceAll(vibe.DeclaredHookCommand(fmt.Sprint(r["command"])), ".vibe/hooks/", agnosticScriptsDir+"/")}
		rest := maps.Clone(r)
		delete(rest, "name")
		delete(rest, "type")
		delete(rest, "command")
		if len(rest) > 0 {
			meta["x-vibe"] = rest
		}
		if err := im.writeHookSpecFile(im.importSourcePath(root, src.Hooks), name, meta); err != nil {
			return err
		}
	}
	if _, err := im.mirrorMainFile(root, mainFile); err != nil {
		return err
	}
	return im.captureHookScripts(root, "vibe")
}
func importVibeMCPRecords(records []map[string]any, dst string) error {
	return importer{}.importVibeMCPRecords(records, dst)
}

func (im importer) importVibeMCPRecords(records []map[string]any, dst string) error {
	if err := validateImportedVibeMCPNames("vibe MCP import", records); err != nil {
		return err
	}
	if err := im.importMkdirAll(dst); err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	servers, err := vibeMCPDocs(records)
	if err != nil {
		return err
	}
	normalized, _ := jsonvalue.JSONRoundTrip(servers).(map[string]any)
	for name, raw := range normalized {
		server, _ := raw.(map[string]any)
		if err := guardVibeCredentials("vibe MCP "+name, server); err != nil {
			return err
		}
		adapters.EscapeMCPLiterals("vibe", server)
	}
	_, err = im.writeMCPSpecs(normalized, dst)
	return err
}
func vibeMCPDocs(records []map[string]any) (map[string]any, error) {
	servers := map[string]any{}
	for _, r := range records {
		name, _ := r["name"].(string)
		if name == "" {
			return nil, errors.New("vibe MCP import: missing server name")
		}
		rest := maps.Clone(r)
		delete(rest, "name")
		meta := map[string]any{}
		switch rest["transport"] {
		case "http", "streamable-http":
			meta["type"] = "http"
		case nil, "stdio":
			meta["type"] = "stdio"
		default:
			return nil, fmt.Errorf("vibe MCP %s: unsupported transport %v", name, rest["transport"])
		}
		delete(rest, "transport")
		for _, key := range []string{"args", "env", "cwd", "url", "disabled"} {
			if v, ok := rest[key]; ok {
				meta[key] = v
				delete(rest, key)
			}
		}
		if cmd, ok := rest["command"].(string); ok {
			meta["command"] = cmd
			delete(rest, "command")
		} else if argv := jsonvalue.StringSlice(jsonvalue.JSONRoundTrip(rest["command"])); len(argv) > 0 {
			meta["command"] = argv[0]
			nativeArgs, ok := meta["args"]
			if !ok {
				nativeArgs = []any{}
			}
			portableArgs := append([]string(nil), argv[1:]...)
			portableArgs = append(portableArgs, jsonvalue.StringSlice(jsonvalue.JSONRoundTrip(nativeArgs))...)
			if len(portableArgs) > 0 {
				meta["args"] = portableArgs
			}
			rest["args"] = nativeArgs
		}
		if len(rest) > 0 {
			meta["x-vibe"] = rest
		}
		servers[name] = meta
	}
	return servers, nil
}

func nativeTOMLRecords(path, key string, value any) ([]map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	switch records := value.(type) {
	case []map[string]any:
		return records, nil
	case []any:
		out := make([]map[string]any, 0, len(records))
		for _, r := range records {
			m, ok := r.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: %s must be an array of tables", path, key)
			}
			out = append(out, m)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: %s must be an array of tables", path, key)
}

func guardVibeCredentials(path string, doc map[string]any) error {
	field := ""
	jsonvalue.WalkStrings("", "", jsonvalue.JSONRoundTrip(doc), func(p, key, value string) {
		if field != "" {
			return
		}
		named := preview.CredentialKey(key) && !preview.RefOnly(value) && preview.SecretValue(preview.DetectorText(value), false, preview.WeakCredential)
		if named || preview.CredentialDetected(value) {
			field = strings.TrimPrefix(p, ".")
		}
	})
	if field != "" {
		return fmt.Errorf("%s: %s holds a literal credential; keep it in user configuration or use Vibe's native environment-variable setting before importing", path, field)
	}
	return nil
}

func validateImportedVibeHookNames(path string, records []map[string]any) error {
	if _, err := textedit.NamedTOMLRecords(path, records); err != nil {
		return err
	}
	for _, record := range records {
		name, _ := record["name"].(string)
		if err := spec.ValidateName(spec.KindHook, name); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

func validateImportedVibeMCPNames(path string, records []map[string]any) error {
	if _, err := adapters.UserMCPArrayIdentities("vibe", records); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, record := range records {
		name, _ := record["name"].(string)
		if err := spec.ValidateName(spec.KindMCP, name); err != nil {
			return fmt.Errorf("%s: MCP %q: %w", path, name, err)
		}
	}
	return nil
}

// validateVibeImport refuses, before anything is written, Vibe MCP
// servers and hooks whose names the import cannot keep.
func validateVibeImport(root string, cfg *config.Config) error {
	return importer{}.validateVibeImport(root, cfg)
}

func (im importer) validateVibeImport(root string, cfg *config.Config) error {
	if err := im.validateVibeMCPImport(root, cfg); err != nil {
		return err
	}
	hooks := cfg.Outputs["vibe"].HooksFile
	if hooks == "" {
		hooks = ".vibe/hooks.toml"
	}
	path := filepath.Join(root, hooks)
	doc, err := im.readVibeTOML(path)
	if err != nil {
		return err
	}
	records, err := nativeTOMLRecords(path, "hooks", doc["hooks"])
	if err != nil {
		return err
	}
	return validateImportedVibeHookNames(path, records)
}

func (im importer) validateVibeMCPImport(root string, cfg *config.Config) error {
	conf, mcp := ".vibe/config.toml", ""
	if cfg != nil {
		if cfg.Outputs["vibe"].ConfFile != "" {
			conf = cfg.Outputs["vibe"].ConfFile
		}
		mcp = cfg.Outputs["vibe"].MCPFile
	}
	paths := []string{conf}
	if mcp != "" && mcp != conf {
		paths = append(paths, mcp)
	}
	for _, relative := range paths {
		path := filepath.Join(root, relative)
		doc, err := im.readVibeTOML(path)
		if err != nil {
			return err
		}
		records, err := nativeTOMLRecords(path, "mcp_servers", doc["mcp_servers"])
		if err != nil {
			return err
		}
		if err := validateImportedVibeMCPNames(path, records); err != nil {
			return err
		}
	}
	return nil
}

func scopeVibeSkillFields(data []byte) ([]byte, error) {
	return importNativeAgentFields(data, "vibe", "allowed-tools")
}
