package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func (plan *packApplyPlan) putSkill(skill packApplySkill) error {
	if !validPackApplySkillPath(skill.target, skill.path) || len(skill.files) == 0 {
		return fmt.Errorf("%s: invalid native skill folder", skill.path)
	}
	info, err := plan.root.Lstat(skill.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: %w", skill.path, err)
	}
	if info != nil && !info.IsDir() {
		return fmt.Errorf("%s: existing skill path is not a real directory", skill.path)
	}
	if info != nil {
		return plan.checkPresentSkill(skill)
	}
	if file, planned := plan.files[skill.files[0].path]; planned && file.After != nil {
		return plan.checkPresentSkill(skill)
	}
	for owner, other := range plan.otherPacks {
		if slices.ContainsFunc(other.state.Skills, func(folder appliedPackSkill) bool { return samePath(folder.Path, skill.path) }) {
			return fmt.Errorf("%s: skill folder belongs to pack %s", skill.path, owner)
		}
	}
	plan.record.Skills = slices.DeleteFunc(plan.record.Skills, func(folder appliedPackSkill) bool { return samePath(folder.Path, skill.path) })
	item := appliedPackSkill{Target: skill.target, Path: skill.path}
	paths := make([]string, 0, len(skill.files))
	for _, asset := range skill.files {
		if !strings.HasPrefix(asset.path, skill.path+"/") {
			return fmt.Errorf("%s: skill asset is outside %s", asset.path, skill.path)
		}
		file, err := plan.file(asset.path)
		if err != nil {
			return err
		}
		if file.Before.Info() != nil || file.After != nil {
			return fmt.Errorf("%s: skill asset already exists", asset.path)
		}
		file.After = bytes.Clone(asset.data)
		if file.After == nil {
			file.After = []byte{}
		}
		file.Mode = packApplyAssetMode(asset.mode)
		item.Files = append(item.Files, appliedPackAsset{Path: asset.path, Hash: appliedPackHash(asset.data), Mode: file.Mode})
		paths = append(paths, asset.path)
	}
	plan.record.Skills = append(plan.record.Skills, item)
	plan.actions = append(plan.actions, packApplyAction{Target: skill.target, Path: skill.path, Files: paths, Action: "add"})
	return nil
}

func (plan *packApplyPlan) checkPresentSkill(skill packApplySkill) error {
	for _, asset := range skill.files {
		if !strings.HasPrefix(asset.path, skill.path+"/") {
			return fmt.Errorf("%s: skill asset is outside %s", asset.path, skill.path)
		}
		file, err := plan.file(asset.path)
		if err != nil {
			return err
		}
		mode := file.Mode
		if mode == 0 && file.Before.Info() != nil {
			mode = file.Before.Info().Mode().Perm()
		}
		if mode == 0 || !packApplyModeEqual(mode, packApplyAssetMode(asset.mode)) || !bytes.Equal(file.After, asset.data) {
			return fmt.Errorf("%s: skill folder already exists with different content; keeping its files", skill.path)
		}
	}
	plan.actions = append(plan.actions, packApplyAction{Target: skill.target, Path: skill.path, Action: "present"})
	return nil
}

func packApplyAssetMode(mode fs.FileMode) fs.FileMode {
	if mode.Perm() == 0 {
		return 0o644
	}
	return mode.Perm()
}

func packApplyModeEqual(a, b fs.FileMode) bool {
	if runtime.GOOS == "windows" {
		return a&0o200 == b&0o200
	}
	return a.Perm() == b.Perm()
}

func (plan *packApplyPlan) removeSkills() error {
	previous := plan.record.Skills
	plan.record.Skills = nil
	for _, folder := range previous {
		kept, err := plan.removeSkill(folder)
		if err != nil {
			return err
		}
		if len(kept) != 0 {
			folder.Files = kept
			plan.record.Skills = append(plan.record.Skills, folder)
		}
	}
	return nil
}

func (plan *packApplyPlan) removeSkill(folder appliedPackSkill) ([]appliedPackAsset, error) {
	var kept []appliedPackAsset
	for _, asset := range folder.Files {
		file, err := plan.file(asset.Path)
		if err != nil {
			return nil, err
		}
		if file.Before.Info() == nil {
			continue
		}
		if appliedPackHash(file.Before.Data()) != asset.Hash || !packApplyModeEqual(file.Before.Info().Mode(), asset.Mode) {
			kept = append(kept, asset)
			plan.actions = append(plan.actions, packApplyAction{Target: folder.Target, Path: asset.Path, Action: "skip", Reason: "skill file changed since apply"})
			continue
		}
		if err := checkPackApplyWritable(asset.Path, file.Before); err != nil {
			return nil, err
		}
		file.Remove = true
		file.After = nil
		plan.actions = append(plan.actions, packApplyAction{Target: folder.Target, Path: asset.Path, Action: "remove"})
		for path := filepath.ToSlash(filepath.Dir(asset.Path)); path != "."; path = filepath.ToSlash(filepath.Dir(path)) {
			info, err := plan.root.Lstat(path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if info.IsDir() {
				plan.removeDirs[path] = info
			}
			if path == folder.Path {
				break
			}
		}
	}
	return kept, nil
}
