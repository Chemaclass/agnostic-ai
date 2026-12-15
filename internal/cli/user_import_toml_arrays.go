package cli

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/vibe"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func stageUserTOMLArrays(home, stage string, targets []string, b spec.Bundle, state userState) error {
	im := importer.Importer{Files: cliImportFiles()}
	for _, target := range targets {
		g := userTargets[target]
		if target == "kimi" {
			path := g.path(home, g.hooks)
			doc, err := im.ReadVibeTOML(path)
			if err != nil {
				return err
			}
			records, err := textedit.NativeTOMLRecords(path, "hooks", doc["hooks"])
			if err != nil {
				return err
			}
			previous, err := kimiHookPrevious(path, state.Hooks[target]["records"])
			if err != nil {
				return err
			}
			var user []map[string]any
			for id, r := range kimiHookRecordsByID(records) {
				if !jsonvalue.SameSetting(r, previous[id]) {
					user = append(user, r)
				}
			}
			if err := im.ImportKimiHooks(path, user, filepath.Join(stage, "hooks")); err != nil {
				return err
			}
			continue
		}

		if g.hooksFormat == "vibe-toml" {
			path := g.path(home, g.hooks)
			doc, err := im.ReadVibeTOML(path)
			if err != nil {
				return err
			}
			records, err := textedit.NativeTOMLRecords(path, "hooks", doc["hooks"])
			if err != nil {
				return err
			}
			if err := importer.ValidateImportedVibeHookNames(path, records); err != nil {
				return err
			}
			owned, err := textedit.NamedTOMLAnyRecords(path, state.Hooks[target]["records"])
			if err != nil {
				return err
			}
			for _, r := range records {
				name, _ := r["name"].(string)
				if jsonvalue.SameSetting(r, owned[name]) {
					continue
				}
				covered := false
				for _, e := range b.Hooks {
					if e.Name == name && e.EmitsTo(target) {
						covered = true
						break
					}
				}
				if covered {
					continue
				}
				meta := map[string]any{"name": name, "target": target, "event": r["type"], "command": vibe.DeclaredHookCommand(fmt.Sprint(r["command"]))}
				rest := maps.Clone(r)
				delete(rest, "name")
				delete(rest, "type")
				delete(rest, "command")
				if len(rest) > 0 {
					meta["x-"+target] = rest
				}
				if err := im.ImportMkdirAll(filepath.Join(stage, "hooks")); err != nil {
					return fmt.Errorf("create hook source directory: %w", err)
				}
				if err := im.WriteHookSpecFile(filepath.Join(stage, "hooks"), name, meta); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func stageUserMCPArray(path, key, target, dir string, homeRecords []map[string]any, previous map[string]any, skip func(string, string, string) error) (map[string]any, error) {
	im := importer.Importer{Files: cliImportFiles()}
	doc, err := im.ReadVibeTOML(path)
	if err != nil {
		return nil, err
	}
	records, err := textedit.NativeTOMLRecords(path, key, doc[key])
	if err != nil {
		return nil, err
	}
	if err := importer.ValidateImportedVibeMCPNames(path, records); err != nil {
		return nil, err
	}
	homeIDs, err := adapters.UserMCPArrayIdentities(target, homeRecords)
	if err != nil {
		return nil, err
	}
	homeByName, err := textedit.NamedTOMLRecords(path, homeRecords)
	if err != nil {
		return nil, err
	}
	current := map[string]tomlArrayRecord{}
	for _, r := range records {
		current[r["name"].(string)] = tomlArrayRecord{value: r}
	}
	if _, err := reconcileVibeMCPNames(path, nil, current, previous, nil); err != nil {
		return nil, err
	}
	var user []map[string]any
	native := map[string]any{}
	for _, r := range records {
		name, _ := r["name"].(string)
		if jsonvalue.SameSetting(r, previous[name]) {
			continue
		}
		ids, err := adapters.UserMCPArrayIdentities(target, []map[string]any{r})
		if err != nil {
			return nil, err
		}
		for id := range ids {
			if sourceName, covered := homeIDs[id]; covered {
				if !jsonvalue.SameSetting(adapters.CanonicalUserArrayRecord(target, key, r), adapters.CanonicalUserArrayRecord(target, key, homeByName[sourceName])) {
					return nil, fmt.Errorf("%s: MCP %q conflicts with existing home spec %q (native identity %q)", path, name, sourceName, id)
				}
				name = ""
			}
		}
		if name == "" {
			continue
		}
		user = append(user, r)
		native[name] = jsonvalue.JSONRoundTrip(r)
	}
	safe := map[string]any{}
	for _, r := range user {
		name, _ := r["name"].(string)
		probe := maps.Clone(r)
		if auth, ok := r["auth"].(map[string]any); ok {
			if h, ok := auth["headers"]; ok {
				probe["headers"] = h
			}
		}
		safe[name] = probe
	}
	if err := importer.WithoutMCPCredentials(target, safe, skip); err != nil {
		return nil, err
	}
	if err := importer.WithoutDataStreamMCPNames(namesDataStream, target, path, dir, safe, skip); err != nil {
		return nil, err
	}
	user = slices.DeleteFunc(user, func(r map[string]any) bool {
		name, _ := r["name"].(string)
		_, ok := safe[name]
		if !ok {
			delete(native, name)
		}
		return !ok
	})
	if err := im.ImportVibeMCPRecords(user, dir); err != nil {
		return nil, err
	}
	return native, nil
}
func validateUserTOMLNames(home string, targets []string) error {
	var im importer.Importer
	for _, target := range targets {
		g := userTargets[target]
		if target == "vibe" {
			path := g.mcpPath(home)
			doc, err := im.ReadVibeTOML(path)
			if err != nil {
				return err
			}
			records, err := textedit.NativeTOMLRecords(path, g.mcp.key, doc[g.mcp.key])
			if err != nil {
				return err
			}
			if err := importer.ValidateImportedVibeMCPNames(path, records); err != nil {
				return err
			}
		}
		if g.hooksFormat != "vibe-toml" {
			continue
		}
		path := g.path(home, g.hooks)
		doc, err := im.ReadVibeTOML(path)
		if err != nil {
			return err
		}
		records, err := textedit.NativeTOMLRecords(path, "hooks", doc["hooks"])
		if err != nil {
			return err
		}
		if err := importer.ValidateImportedVibeHookNames(path, records); err != nil {
			return err
		}
	}
	return nil
}
