package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func previewMCPSpec(target, name, path, format string, server map[string]any) ([]byte, []string, error) {
	if err := spec.ValidateMCPNames([]string{name}); err != nil {
		return nil, nil, err
	}
	copy, ok := jsonvalue.JSONRoundTrip(server).(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s: MCP server %s is not an object", path, name)
	}
	servers := map[string]any{name: copy}
	switch target {
	case "codex":
		if format != "toml" {
			return nil, nil, fmt.Errorf("%s: unsupported Codex MCP format", path)
		}
		var im importer.Importer
		_, native, err := im.ReadCodexConfigTOMLFile(path)
		if err != nil {
			return nil, nil, err
		}
		entry, ok := native[name]
		if !ok {
			return nil, nil, fmt.Errorf("%s: MCP server %s no longer exists", path, name)
		}
		servers = importer.CodexMCPDocs(map[string]importer.CodexMCPEntry{name: entry})
	case "grok":
		servers = importer.GrokMCPDocs(servers)
	case "opencode":
		servers[name] = importer.OpencodeMCPSpec(copy)
	case "kilo":
		servers[name] = importer.NormalizeOpencodeMCPEntry(copy)
	case "windsurf":
		importer.NormalizeWindsurfMCPEntry(copy)
	case "vibe":
		copy["name"] = name
		var err error
		servers, err = importer.VibeMCPDocs([]map[string]any{copy})
		if err != nil {
			return nil, nil, err
		}
	case "zed":
		if field := importer.McpOAuthCredential(copy["oauth"]); field != "" {
			return nil, nil, mcpImportCredentialError(name, field)
		}
		var skipped []importer.McpLiteralRef
		servers, skipped = importer.ZedMCPDocs(servers)
		if len(skipped) > 0 {
			return nil, nil, mcpImportCredentialError(name, skipped[0].Field)
		}
	case "factory":
		importer.NormalizeFactoryMCPEntry(copy)
	}
	if target != "codex" {
		importer.NormalizeImportedMCP(target, servers)
	}
	for _, ref := range importer.ReferenceMCPLiteralsFor(target, servers) {
		if ref.LeftOut {
			return nil, nil, mcpImportCredentialError(name, ref.Field)
		}
	}
	entry, ok := servers[name].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s: MCP server %s has no importable command or URL", path, name)
	}
	variables := map[string]bool{}
	unsafe := ""
	jsonvalue.WalkStrings("", "", jsonvalue.JSONRoundTrip(entry), func(field, key, value string) {
		if unsafe == "" && !importer.OpencodeMCPEnvReference(target, field, value) && (preview.CredentialDetected(value) || preview.CredentialKey(key) && !preview.RefOnly(value) && preview.SecretValue(preview.DetectorText(value), false, preview.WeakCredential)) {
			unsafe = strings.TrimPrefix(field, ".")
		}
		for _, token := range spec.EnvRefTokens(value) {
			if token.Known() && !token.EditorVariable() {
				variables[token.Name] = true
			}
		}
	})
	if unsafe != "" {
		return nil, nil, mcpImportCredentialError(name, unsafe)
	}
	delete(entry, "name")
	data, err := importer.EncodeMCPSpec(name, entry, nil)
	if err != nil {
		return nil, nil, err
	}
	return data, slices.Sorted(maps.Keys(variables)), nil
}

func mcpImportCredentialError(name, field string) error {
	return fmt.Errorf("MCP server %s: left out; %s holds a credential import cannot rewrite", name, field)
}
