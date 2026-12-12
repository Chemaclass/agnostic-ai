package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const augmentNativeSettingsFile = "augment-native.yaml"
const augmentConflictRemedy = ". Edit or remove the conflicting entry in this file, then run `agnostic-ai import augment` again"

func (im importer) augmentNativeImportValues(root string, src config.Sources, snapshot *augmentImportSnapshot) (map[string]any, error) {
	path, native := snapshot.path, snapshot.native
	destination := filepath.Join(im.importSourcePath(root, src.Settings), augmentNativeSettingsFile)
	if native["mcpServers"] == nil && native["hooks"] == nil {
		if _, err := im.readRegular(destination); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, fmt.Errorf("read %s: %w", destination, err)
		}
	}
	cfg, bundle, err := im.loadImportProject(root)
	if err != nil {
		return nil, fmt.Errorf("inspect existing Augment specs: %w", err)
	}
	full := spec.Bundle{MCPs: bundle.MCPs, Hooks: bundle.Hooks, Settings: bundle.Settings}.WithSharedOnlyKindsFrom(bundle)
	authored := full
	dst := specPathKey(destination)
	var existing map[string]any
	authored.Settings = slices.DeleteFunc(slices.Clone(full.Settings), func(entry spec.Entry) bool {
		if specPathKey(entry.Path) != dst {
			return false
		}
		existing = entry.Meta
		return true
	})
	prior := newProjectSessionWithAccess(im.files, adapters.DiscardNotes)
	if filepath.Clean(root) != "." {
		prior.SetProjectRoot(root)
	}
	managed, err := im.augmentManagedSettings(cfg, authored)
	if err != nil {
		return nil, fmt.Errorf("render existing Augment specs: %w", err)
	}
	previous, _ := existing["x-augment"].(map[string]any)
	previousServers, _ := previous["mcpServers"].(map[string]any)
	servers, _ := native["mcpServers"].(map[string]any)
	managedServers, managedServerMap := managed["mcpServers"].(map[string]any)
	if len(servers) > 0 && managed["mcpServers"] != nil && !managedServerMap {
		return nil, fmt.Errorf("import %s: MCP servers conflict with an existing Augment spec"+augmentConflictRemedy, path)
	}
	keepServers := map[string]any{}
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		value := servers[name]
		if prior.ClaimsUnchangedJSON(path, &snapshot.ordered, "mcpServers", name) {
			var ok bool
			if value, ok = previousServers[name]; !ok {
				continue
			}
		}
		if owned, ok := managedServers[name]; ok {
			if !sameJSON(owned, value) {
				return nil, fmt.Errorf("import %s: MCP server %q conflicts with an existing Augment spec"+augmentConflictRemedy, path, name)
			}
			continue
		}
		keepServers[name] = value
	}
	hooks, _ := native["hooks"].(map[string]any)
	hooksUnchanged := prior.ClaimsUnchangedJSON(path, &snapshot.ordered, "hooks")
	if hooksUnchanged {
		hooks, _ = previous["hooks"].(map[string]any)
	}
	managedHooks, _ := managed["hooks"].(map[string]any)
	keepHooks, err := im.augmentNativeHooksWithoutOwners(path, hooks, managedHooks)
	if err != nil {
		return nil, err
	}
	if !hooksUnchanged && len(keepHooks) > 0 {
		if err := im.checkAugmentHookImportOwnership(cfg, full, path); err != nil {
			return nil, err
		}
	}
	values := maps.Clone(previous)
	if values == nil {
		values = map[string]any{}
	}
	delete(values, "mcpServers")
	delete(values, "hooks")
	if len(keepServers) > 0 {
		values["mcpServers"] = keepServers
	}
	if len(keepHooks) > 0 {
		values["hooks"] = keepHooks
	}
	if len(values) == 0 && existing == nil {
		return nil, nil
	}
	if sameJSON(previous, values) {
		return nil, nil
	}
	doc := maps.Clone(existing)
	if doc == nil {
		doc = map[string]any{}
	}
	doc["x-augment"] = values
	return doc, nil
}

func (im importer) captureAugmentSettings(cfg *config.Config, bundle spec.Bundle) (adapters.CapturedFile, error) {
	if len(bundle.MCPs)+len(bundle.Hooks)+len(bundle.Settings) == 0 {
		return adapters.CapturedFile{}, nil
	}
	sess := newProjectPredictingSession()
	sess.SetProjectFileAccess(im.files)
	sess.StartWritesOnlyCapture()
	// In dry run the merge starts empty, so this captures only emitted
	// claims and does not reopen the settings file we already read.
	err := emitAdapter(sess, augment.Adapter{}, bundle, cfg, true)
	files := sess.StopCapture()
	if err != nil {
		return adapters.CapturedFile{}, err
	}
	path := filepath.Clean(augment.SettingsFilePath(cfg))
	for _, file := range files {
		if file.Merged && filepath.Clean(file.Path) == path {
			return file, nil
		}
	}
	return adapters.CapturedFile{}, nil
}

func (im importer) augmentManagedSettings(cfg *config.Config, bundle spec.Bundle) (map[string]any, error) {
	file, err := im.captureAugmentSettings(cfg, bundle)
	if err != nil || file.Path == "" {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(file.Content), &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", file.Path, err)
	}
	managed := map[string]any{}
	servers := map[string]any{}
	for _, claim := range file.Keys {
		switch {
		case len(claim.Path) == 1 && claim.Path[0] == "hooks":
			managed["hooks"] = doc["hooks"]
		case len(claim.Path) == 1 && claim.Path[0] == "mcpServers":
			managed["mcpServers"] = doc["mcpServers"]
		case len(claim.Path) == 2 && claim.Path[0] == "mcpServers":
			if all, ok := doc["mcpServers"].(map[string]any); ok {
				servers[claim.Path[1]] = all[claim.Path[1]]
			}
		}
	}
	if _, ok := managed["mcpServers"]; !ok {
		managed["mcpServers"] = servers
	}
	return managed, nil
}

func (im importer) checkAugmentHookImportOwnership(cfg *config.Config, full spec.Bundle, path string) error {
	prior := projectLedger{}
	for _, old := range prior.MergedKeys(path) {
		if !slices.Equal(old.Path, []string{"hooks"}) || old.Sum == "" {
			continue
		}
		// The prior claim includes the imported overlay. Only the complete
		// render can tell whether a native-only handler belonged to that claim.
		file, err := im.captureAugmentSettings(cfg, full)
		if err != nil {
			return fmt.Errorf("render existing Augment hooks: %w", err)
		}
		for _, current := range file.Keys {
			if slices.Equal(current.Path, old.Path) && current.Sum == old.Sum && (old.Order == "" || current.Order == old.Order) {
				return nil
			}
		}
		return fmt.Errorf("import %s: native hooks and Augment specs both changed since the last sync, so import cannot identify which hooks belong to the specs", path)
	}
	return nil
}

func (im importer) augmentNativeHooksWithoutOwners(path string, native, managed map[string]any) (map[string]any, error) {
	result := map[string]any{}
	for _, event := range slices.Sorted(maps.Keys(native)) {
		raw := native[event]
		managedGroups, _ := managed[event].([]any)
		groups, ok := raw.([]any)
		if !ok {
			if len(managedGroups) > 0 {
				return nil, fmt.Errorf("import %s: %s hooks conflict with an existing Augment spec"+augmentConflictRemedy, path, event)
			}
			result[event] = raw
			continue
		}
		owned := map[augmentHookIdentity][]augmentHookOwner{}
		for _, rawGroup := range managedGroups {
			group, _ := rawGroup.(map[string]any)
			matcher, _ := group["matcher"].(string)
			for _, handler := range augmentHookHandlers(group) {
				key := augmentHookKey(matcher, handler)
				owned[key] = append(owned[key], augmentHookOwner{handler, augmentHookGroupOptions(group)})
			}
		}
		var keep []any
		for _, rawGroup := range groups {
			group, ok := rawGroup.(map[string]any)
			handlers, grouped := group["hooks"].([]any)
			if !ok || !grouped {
				keep = append(keep, rawGroup)
				continue
			}
			matcher, _ := group["matcher"].(string)
			var residual []any
			for _, candidate := range handlers {
				handler, _ := candidate.(map[string]any)
				key := augmentHookKey(matcher, handler)
				local := im.guardScope().local
				if key.command != "" && local != nil && local.hooks.owner("augment", foldHookEvent(event), matcher, hookCommandKey(key.command)) != "" {
					local.dropsHookCommand("augment", event, matcher, key.command)
					continue
				}
				if records := owned[key]; len(records) > 0 {
					options := augmentHookGroupOptions(group)
					if !slices.ContainsFunc(records, func(owner augmentHookOwner) bool {
						return sameJSON(owner.handler, handler) && sameJSON(owner.options, options)
					}) {
						return nil, fmt.Errorf("import %s: %s hook conflicts with an existing Augment spec"+augmentConflictRemedy, path, event)
					}
					continue
				}
				residual = append(residual, candidate)
			}
			switch {
			case len(residual) == len(handlers):
				keep = append(keep, rawGroup)
			case len(residual) > 0:
				cloned := maps.Clone(group)
				cloned["hooks"] = residual
				keep = append(keep, cloned)
			}
		}
		if len(groups) == 0 {
			result[event] = raw
		} else if len(keep) > 0 {
			result[event] = keep
		}
	}
	return result, nil
}

type augmentHookOwner struct {
	handler, options map[string]any
}

func augmentHookGroupOptions(group map[string]any) map[string]any {
	options := maps.Clone(group)
	delete(options, "matcher")
	delete(options, "hooks")
	return options
}

type augmentHookIdentity struct {
	matcher, kind, command string
}

func augmentHookKey(matcher string, handler map[string]any) augmentHookIdentity {
	if matcher == "" {
		matcher = ".*"
	}
	kind, _ := handler["type"].(string)
	command, _ := handler["command"].(string)
	if kind == "" {
		kind = "command"
	}
	return augmentHookIdentity{matcher, kind, adapters.ExecFormCommand(command, jsonvalue.StringSlice(handler["args"]))}
}

func augmentHookHandlers(group map[string]any) []map[string]any {
	raw, _ := group["hooks"].([]any)
	entries := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if handler, ok := item.(map[string]any); ok {
			entries = append(entries, handler)
		}
	}
	return entries
}
