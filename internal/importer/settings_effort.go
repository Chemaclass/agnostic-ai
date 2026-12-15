package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// settingsEffortPlan says where an imported native repository effort goes.
type settingsEffortPlan int

const (
	// effortStays leaves the native value where it is: nothing in the
	// settings specs would replace it on the next sync.
	effortStays settingsEffortPlan = iota
	// effortPromote moves it into the portable settings `effort`.
	effortPromote
	// effortOverride keeps it under x-<target>, because another settings
	// spec already sets an effort that would replace it.
	effortOverride
	// effortGiven drops it: the settings specs left after the import give
	// target that effort, through a model tier or the importer's own spec.
	// A copy would stop sync from following a later tier change.
	effortGiven
)

// importKeepsOwnSettings names the targets whose importer leaves its own
// settings spec as written when it promotes no effort.
var importKeepsOwnSettings = map[string]bool{"codex": true}

// planSettingsEffort decides where target's native repository effort
// value goes. own is the settings file this importer writes, which a
// re-import replaces, so it never counts as another spec.
func (im Importer) planSettingsEffort(target string, value any, settingsDir, own string) (settingsEffortPlan, string, error) {
	level, ok := value.(string)
	if !ok || level == "" {
		return effortStays, "", nil
	}
	others, err := im.otherSettingsSpecsFor(target, settingsDir, filepath.Join(settingsDir, own))
	if err != nil {
		return effortStays, "", err
	}
	for _, entry := range others {
		if _, set := entry.Meta["effort"]; set {
			resolved := adapters.SettingsEffort(others, target)
			if resolved == nil || resolved == level {
				return effortStays, level, nil
			}
			return effortOverride, level, nil
		}
	}
	if !adapters.AcceptsSettingsEffort(target, level) {
		return effortStays, level, nil
	}
	after, err := im.settingsSpecsAfterImport(target, settingsDir, own)
	if err != nil {
		return effortStays, "", err
	}
	rewritesOwnEffort := !importKeepsOwnSettings[target] && im.settingsSpecEntry(filepath.Join(settingsDir, own), "effort") != nil
	if given, _ := im.settingsEffort(after, target); given == level && !rewritesOwnEffort {
		return effortGiven, level, nil
	}
	return effortPromote, level, nil
}

// settingsSpecsAfterImport reads the settings specs under dir that sync
// sends to target, as the import leaves them: own is left out, since the
// import rewrites it, unless target's importer keeps it as written.
func (im Importer) settingsSpecsAfterImport(target, dir, own string) ([]spec.Entry, error) {
	specs, err := im.otherSettingsSpecsFor(target, dir, "")
	if err != nil || importKeepsOwnSettings[target] {
		return specs, err
	}
	ownPath := filepath.Join(dir, own)
	return slices.DeleteFunc(specs, func(entry spec.Entry) bool { return entry.Path == ownPath }), nil
}

// settingsEffort is the repository effort sync writes for target from
// specs once their model tiers apply, and the tier that gives it, or ""
// when a spec sets it itself.
func (im Importer) settingsEffort(specs []spec.Entry, target string) (any, string) {
	b := spec.Bundle{Settings: slices.Clone(specs)}
	b.ApplyModelTiers(im.configTiers())
	var effort any
	tier := ""
	for i, entry := range b.Settings {
		if value := adapters.SettingsEffort([]spec.Entry{entry}, target); value != nil {
			effort, tier = value, entry.ModelTier
			if _, own := specs[i].Meta["effort"]; own {
				tier = ""
			}
		}
	}
	return effort, tier
}

// otherSettingsSpecsFor reads the settings specs under dir, except own,
// that sync sends to target.
func (im Importer) otherSettingsSpecsFor(target, dir, own string) ([]spec.Entry, error) {
	others, err := im.otherSettingsSpecs(dir, own)
	if err != nil {
		return nil, err
	}
	out := others[:0]
	for _, entry := range others {
		if entry.EmitsTo(target) {
			out = append(out, entry)
		}
	}
	return out, nil
}

// otherSettingsSpecs reads every settings spec under dir except own, in
// the order sync loads them.
func (im Importer) otherSettingsSpecs(dir, own string) ([]spec.Entry, error) {
	var out []spec.Entry
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return filepath.SkipAll
			}
			return walkErr
		}
		if d.IsDir() && path != dir && isPackagesDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() || filepath.Ext(path) != ".yaml" || path == own {
			return nil
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		var meta map[string]any
		if err := yaml.Unmarshal(data, &meta); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		out = append(out, spec.Entry{Kind: spec.KindSettings, Path: path, Meta: meta})
		return nil
	})
	return out, err
}

// settingsEffortSpec returns the settings spec body that carries level
// by plan: the portable `effort`, or the native key under x-<target>.
func settingsEffortSpec(plan settingsEffortPlan, target, nativeKey, level string) map[string]any {
	switch plan {
	case effortPromote:
		return map[string]any{"effort": level}
	case effortOverride:
		return map[string]any{"x-" + target: map[string]any{nativeKey: level}}
	}
	return nil
}

// writeSettingsSpec writes doc as the settings spec file in settingsDir.
func (im Importer) writeSettingsSpec(settingsDir, file string, doc map[string]any) error {
	raw, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal settings %s: %w", file, err)
	}
	return im.writeSettingsBytes(settingsDir, file, raw)
}

// writeSettingsBytes writes raw as the settings spec file in settingsDir.
func (im Importer) writeSettingsBytes(settingsDir, file string, raw []byte) error {
	if err := im.ImportMkdirAll(settingsDir); err != nil {
		return fmt.Errorf("create %s: %w", settingsDir, err)
	}
	dst := filepath.Join(settingsDir, file)
	if err := im.ImportWriteFile(dst, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}
