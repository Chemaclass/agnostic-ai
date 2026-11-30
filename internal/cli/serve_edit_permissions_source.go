package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const permissionCreatedSpec = fieldCreatedMarker + "name: permissions\ndescription: Permission rules.\n"

// permissionSource is the file an edit of key writes for where, its
// scaffold, the files the edit reads, and the shared spec the file is
// or overlays; nil when no spec is loaded yet.
func (h *editHandler) permissionSource(where editAudience, shown, key string) (string, string, []string, *spec.Entry, error) {
	scope, err := loadCheckScope(h.userLevel, h.output.orDefault())
	if err != nil {
		return "", "", nil, nil, err
	}
	edit := overview.PermissionFieldEdit(scope.bundle.Settings, scope.cfg, h.root, h.userLevel)
	if edit.DisabledReason != "" {
		return "", "", nil, nil, fmt.Errorf("permissions: %s", edit.DisabledReason)
	}
	if shown == "" {
		if edit.Path == "" {
			return "", "", nil, nil, errors.New("several editable settings specs exist; choose a path")
		}
		shown = edit.Path
	}
	var chosen spec.Entry
	for _, e := range scope.bundle.Settings {
		if overview.PermissionEditCandidate(e) && slices.Contains(edit.Paths, overview.SettingsTeamPath(h.root, e)) && h.matchesShownSpec(e, shown) {
			chosen = e
			break
		}
	}
	team, local := h.builtinsConfigFiles()
	paths := []string{team, local}
	for _, e := range scope.bundle.Settings {
		for current := &e; current != nil; current = current.Base {
			paths = append(paths, current.Path)
		}
	}
	if chosen.Path != "" {
		if reason := overview.PermissionEditDisabledReason(chosen, h.root); reason != "" && strings.HasPrefix(key, "permissions.") {
			return "", "", nil, nil, fmt.Errorf("%s", reason)
		}
		file, scaffold, err := h.scopedSettingsFile(chosen, key, where)
		if err != nil {
			return "", "", nil, nil, err
		}
		paths = append(paths, filepath.Join(h.root, overview.SettingsOverlayPath(h.userLevel, chosen.Name)))
		var shared *spec.Entry
		switch {
		case chosen.Base != nil:
			shared = chosen.Base
		case !overview.LocalLayer(chosen):
			shared = &chosen
		}
		return file, scaffold, paths, shared, nil
	}
	if len(scope.bundle.Settings) != 0 || shown != edit.Path {
		return "", "", nil, nil, fmt.Errorf("%s is not an editable settings spec of this configuration", shown)
	}
	file := edit.Path
	if !filepath.IsAbs(file) {
		file = filepath.Join(h.root, filepath.FromSlash(file))
	}
	scaffold := permissionCreatedSpec
	if where == audiencePersonal {
		file = filepath.Join(h.root, overview.SettingsOverlayPath(h.userLevel, "permissions"))
		scaffold = settingsOverlayScaffold("permissions")
		if err := h.checkPersonalTarget(file); err != nil {
			return "", "", nil, nil, err
		}
	}
	if _, err := os.Lstat(file); err == nil {
		return "", "", nil, nil, fmt.Errorf("%s exists but is not a loaded settings spec", overviewDisplay(h.root, file))
	} else if !os.IsNotExist(err) {
		return "", "", nil, nil, fmt.Errorf("%s: %w", file, err)
	}
	paths = append(paths, filepath.Join(h.root, overview.SettingsOverlayPath(h.userLevel, "permissions")))
	return file, scaffold, paths, nil, nil
}

func permissionEditRest(data, original []byte, clearing bool) []byte {
	if !clearing || !strings.HasPrefix(string(original), fieldCreatedMarker) {
		return data
	}
	if string(data) == permissionCreatedSpec {
		return nil
	}
	var name string
	mapping, err := yamlDocument(data)
	if err == nil && len(mapping.Content) == 2 && mapping.Content[0].Value == "name" {
		name = mapping.Content[1].Value
	}
	if name != "" && string(data) == settingsOverlayScaffold(name) {
		return nil
	}
	return data
}
