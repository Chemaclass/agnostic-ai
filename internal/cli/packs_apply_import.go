package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
)

type importAppliedPacks struct {
	out     runOutput
	project string
	plan    packApplyPlan
	records map[string]appliedPackSnapshot
	names   []string
	noted   map[string]bool
	modes   map[string]fs.FileMode
}

var appliedImportPreviewFiles struct {
	root  string
	files map[previewFileKey][]previewCopiedFile
}

func holdAppliedImportPreviewFiles(root string, files map[previewFileKey][]previewCopiedFile) func() {
	prior := appliedImportPreviewFiles
	appliedImportPreviewFiles.root = root
	appliedImportPreviewFiles.files = files
	return func() { appliedImportPreviewFiles = prior }
}

func appliedImportPreviewModes() map[string]fs.FileMode {
	if appliedImportPreviewFiles.files == nil {
		return nil
	}
	modes := map[string]fs.FileMode{}
	for _, copies := range appliedImportPreviewFiles.files {
		for _, copy := range copies {
			if rel, err := filepath.Rel(appliedImportPreviewFiles.root, copy.path); err == nil {
				modes[filepath.ToSlash(rel)] = copy.info.Mode().Perm()
			}
		}
	}
	return modes
}

func openImportAppliedPacks(project string) (*importAppliedPacks, error) {
	base, err := filepath.Abs(project)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", project, err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", base, err)
	}
	info, err := root.Lstat(defaultBaseDir)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		_ = root.Close()
		return nil, nil
	}
	if err != nil {
		_ = root.Close()
		return nil, fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	records, err := readAppliedPacks(root)
	if err != nil || len(records) == 0 {
		_ = root.Close()
		return nil, err
	}
	return &importAppliedPacks{
		project: base,
		plan:    packApplyPlan{root: root, files: map[string]*filetxn.Change{}},
		records: records,
		names:   slices.Sorted(maps.Keys(records)),
		noted:   map[string]bool{},
		modes:   appliedImportPreviewModes(),
	}, nil
}

func (p *importAppliedPacks) close() {
	if p != nil {
		_ = p.plan.root.Close()
	}
}

func (p *importAppliedPacks) relativePath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(p.project, abs)
	slash := filepath.ToSlash(rel)
	if err != nil || !validPackApplyPath(slash) {
		return ""
	}
	return slash
}

func (p *importAppliedPacks) note(name string) {
	if p.noted[name] {
		return
	}
	p.noted[name] = true
	arg := newRenderPathArg(name)
	if strings.HasPrefix(name, "-") {
		arg = "-- " + strings.Replace(arg, "./", "", 1)
	}
	p.out.OrDefault(defaultOutput).Keptf("note: import skipped entries still owned by applied pack %q. Run `agnostic-ai packs apply --remove %s`, then `agnostic-ai packs add <source>` and `agnostic-ai sync`.\n", name, arg)
}

func (im importer) skipAppliedPackMCPs(path, container string, data []byte) (map[string]bool, error) {
	view := im.guardScope().view
	if view == nil || view.appliedPacks == nil {
		return nil, nil
	}
	p := view.appliedPacks
	rel := p.relativePath(path)
	if rel == "" {
		return nil, nil
	}
	skipped := map[string]bool{}
	for _, name := range p.names {
		for _, entry := range p.records[name].state.MCPs {
			if entry.Path != rel || entry.Container != container {
				continue
			}
			file, err := p.plan.file(rel)
			if err != nil {
				return nil, err
			}
			if !bytes.Equal(file.Before.Data(), data) {
				return nil, nil
			}
			owned, err := p.plan.ownsMCP(entry)
			if err != nil {
				return nil, err
			}
			if owned {
				skipped[entry.Name] = true
				p.note(name)
			}
		}
	}
	return skipped, nil
}

func (im importer) skipAppliedPackSkill(path string) (bool, error) {
	view := im.guardScope().view
	if view == nil || view.appliedPacks == nil {
		return false, nil
	}
	p := view.appliedPacks
	rel := p.relativePath(path)
	if rel == "" {
		return false, nil
	}
	for _, name := range p.names {
		for _, folder := range p.records[name].state.Skills {
			if folder.Path != rel {
				continue
			}
			owned, err := p.ownsSkill(folder)
			if err != nil {
				return false, err
			}
			if owned {
				p.note(name)
				return true, nil
			}
		}
	}
	return false, nil
}

func (p *importAppliedPacks) ownsSkill(folder appliedPackSkill) (bool, error) {
	infos := map[string]bool{folder.Path: true}
	for _, asset := range folder.Files {
		owned, err := p.ownsAsset(asset)
		if err != nil || !owned {
			return false, err
		}
		infos[asset.Path] = false
		for dir := filepath.ToSlash(filepath.Dir(asset.Path)); strings.HasPrefix(dir, folder.Path+"/"); dir = filepath.ToSlash(filepath.Dir(dir)) {
			infos[dir] = true
		}
	}
	if _, hasDoc := infos[folder.Path+"/SKILL.md"]; !hasDoc {
		return false, nil
	}
	visited, extra := 0, false
	err := fs.WalkDir(p.plan.root.FS(), folder.Path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		isDir, known := infos[path]
		if !known || isDir != entry.IsDir() || !isDir && !entry.Type().IsRegular() {
			extra = true
			return fs.SkipAll
		}
		visited++
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("read %s: %w", folder.Path, err)
	}
	return !extra && visited == len(infos), nil
}

func (p *importAppliedPacks) ownsAsset(asset appliedPackAsset) (bool, error) {
	mode, copied := p.modes[asset.Path]
	if !copied {
		return p.plan.ownsAsset(asset)
	}
	file, err := p.plan.file(asset.Path)
	if err != nil {
		return false, err
	}
	// The preview copy adds owner-write even to read-only pack assets.
	return file.Before.Info() != nil && packApplyModeEqual(mode, asset.Mode) && appliedPackHash(file.Before.Data()) == asset.Hash, nil
}
