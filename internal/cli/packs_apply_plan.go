package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/preview"
)

type packApplyPlan struct {
	root       *os.Root
	name       string
	current    appliedPackSnapshot
	record     appliedPack
	otherPacks map[string]appliedPackSnapshot
	files      map[string]*filetxn.Change
	actions    []packApplyAction
	removeDirs map[string]os.FileInfo
}

type packApplyAction struct {
	Target  string   `json:"-"`
	Files   []string `json:"-"`
	Path    string   `json:"path,omitempty"`
	Name    string   `json:"name,omitempty"`
	Action  string   `json:"action"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

func (plan *packApplyPlan) file(path string) (*filetxn.Change, error) {
	if !validPackApplyPath(path) {
		return nil, fmt.Errorf("%s: invalid project file", path)
	}
	if file, ok := plan.files[path]; ok {
		return file, nil
	}
	if _, err := filetxn.CaptureParents(plan.root, []filetxn.Change{{Path: path}}); err != nil {
		return nil, err
	}
	before, err := filetxn.ReadSnapshotAt(plan.root, path)
	if err != nil {
		return nil, err
	}
	file := &filetxn.Change{Path: path, Before: before, After: before.Data()}
	plan.files[path] = file
	return file, nil
}

func checkPackApplyWritable(path string, before filetxn.Snapshot) error {
	if before.Info() != nil {
		if reason := settingsFileShared(before.Info()); reason != "" {
			return fmt.Errorf("%s: %s; keeping the current file", path, reason)
		}
	}
	return nil
}

func (plan *packApplyPlan) putMCP(entry packApplyMCP, force bool) error {
	if err := validatePackApplyMCPDestination(entry); err != nil {
		return err
	}
	file, err := plan.file(entry.path)
	if err != nil {
		return err
	}
	current, exists, err := readPackApplyMCP(file.After, entry)
	if err != nil {
		return err
	}
	if exists && bytes.Equal(current, entry.value) {
		plan.actions = append(plan.actions, packApplyMCPAction(entry, "present"))
		return nil
	}
	for owner, other := range plan.otherPacks {
		for _, claimed := range other.state.MCPs {
			if sameAppliedMCP(claimed, entry) {
				return fmt.Errorf("%s: server %q belongs to pack %s", entry.path, entry.name, owner)
			}
		}
	}
	if exists && !force {
		return fmt.Errorf("%s: server %q already exists with different settings; use --force to replace it", entry.path, entry.name)
	}
	if err := checkPackApplyWritable(entry.path, file.Before); err != nil {
		return err
	}
	container, err := packApplyMCPContainerExists(file.After, entry)
	if err != nil {
		return err
	}
	updated, err := editPackApplyMCP(file.After, entry, false)
	if err != nil {
		return err
	}
	written, found, err := readPackApplyMCP(updated, entry)
	if err != nil {
		return err
	}
	if !found || !bytes.Equal(written, entry.value) {
		return fmt.Errorf("%s: planned server %q differs from the native render", entry.path, entry.name)
	}
	item := appliedPackMCP{
		Target: entry.target, Path: entry.path, Container: entry.container, Name: entry.name,
		Hash: appliedPackHash(written), CreatedFile: file.Before.Info() == nil, CreatedContainer: !container,
	}
	if err := item.inheritCreation(file.After, plan.record.MCPs); err != nil {
		return err
	}
	for _, other := range plan.otherPacks {
		if err := item.inheritCreation(file.After, other.state.MCPs); err != nil {
			return err
		}
	}
	file.After = updated
	matched := slices.IndexFunc(plan.record.MCPs, func(old appliedPackMCP) bool {
		return sameAppliedMCP(old, entry)
	})
	if matched >= 0 {
		plan.record.MCPs[matched] = item
	} else {
		plan.record.MCPs = append(plan.record.MCPs, item)
	}
	action := "add"
	if exists {
		action = "replace"
	}
	plan.actions = append(plan.actions, packApplyMCPAction(entry, action))
	return nil
}

func (item *appliedPackMCP) inheritCreation(data []byte, claims []appliedPackMCP) error {
	for _, old := range claims {
		createdContainer := old.CreatedContainer && old.Container == item.Container
		if !samePath(old.Path, item.Path) || (!old.CreatedFile && !createdContainer) {
			continue
		}
		current, exists, err := readPackApplyMCP(data, old.native())
		if err != nil {
			return err
		}
		if exists && appliedPackHash(current) == old.Hash {
			item.CreatedFile = item.CreatedFile || old.CreatedFile
			item.CreatedContainer = item.CreatedContainer || createdContainer
		}
	}
	return nil
}

func sameAppliedMCP(record appliedPackMCP, entry packApplyMCP) bool {
	return samePath(record.Path, entry.path) && record.Container == entry.container && record.Name == entry.name
}

func packApplyMCPAction(entry packApplyMCP, action string) packApplyAction {
	var launch struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	text := preview.Display(entry.path, string(entry.value)).Text
	if err := json.Unmarshal([]byte(text), &launch); err != nil {
		launch.Command = ""
		launch.Args = nil
	}
	return packApplyAction{Target: entry.target, Path: entry.path, Name: entry.name, Action: action, Command: launch.Command, Args: launch.Args}
}

func (plan *packApplyPlan) removeMCPs() error {
	original := plan.record.MCPs
	plan.record.MCPs = nil
	for _, claimed := range original {
		entry := claimed.native()
		file, err := plan.file(entry.path)
		if err != nil {
			return err
		}
		current, exists, err := readPackApplyMCP(file.After, entry)
		if err != nil {
			return err
		}
		if !exists {
			plan.actions = append(plan.actions, packApplyAction{Target: entry.target, Path: entry.path, Name: entry.name, Action: "skip", Reason: "server absent"})
			continue
		}
		if appliedPackHash(current) != claimed.Hash {
			plan.record.MCPs = append(plan.record.MCPs, claimed)
			plan.actions = append(plan.actions, packApplyAction{Target: entry.target, Path: entry.path, Name: entry.name, Action: "skip", Reason: "server changed since apply"})
			continue
		}
		if err := checkPackApplyWritable(entry.path, file.Before); err != nil {
			return err
		}
		updated, err := editPackApplyMCP(file.After, entry, true)
		if err != nil {
			return err
		}
		if claimed.CreatedContainer {
			updated, err = removeEmptyPackApplyMCPContainer(updated, entry)
			if err != nil {
				return err
			}
		}
		file.After = updated
		trimmed := bytes.TrimSpace(updated)
		if claimed.CreatedFile && (len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}"))) {
			file.Remove = true
			file.After = nil
		}
		plan.actions = append(plan.actions, packApplyAction{Target: entry.target, Path: entry.path, Name: entry.name, Action: "remove"})
	}
	return nil
}

func (plan *packApplyPlan) changes() ([]filetxn.Change, error) {
	paths := make([]string, 0, len(plan.files))
	for path := range plan.files {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	var changes []filetxn.Change
	for _, path := range paths {
		file := plan.files[path]
		if file.Remove || !bytes.Equal(file.Before.Data(), file.After) || file.Before.Info() == nil && file.After != nil {
			change := *file
			change.Prepare = preserveSettingsFileGroup(change.Before.Info())
			changes = append(changes, change)
		}
	}
	path := filepath.ToSlash(appliedPackPath(plan.name))
	record := filetxn.Change{Path: path, Before: plan.current.before, Prepare: preserveSettingsFileGroup(plan.current.before.Info())}
	if len(plan.record.MCPs) == 0 && len(plan.record.Skills) == 0 {
		if plan.current.before.Info() != nil {
			if err := checkPackApplyWritable(path, plan.current.before); err != nil {
				return nil, err
			}
			record.Remove = true
			changes = append(changes, record)
		}
		return changes, nil
	}
	data, err := json.MarshalIndent(plan.record, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%s: encode applied pack: %w", path, err)
	}
	data = append(data, '\n')
	if !bytes.Equal(data, plan.current.before.Data()) {
		if err := checkPackApplyWritable(path, plan.current.before); err != nil {
			return nil, err
		}
		record.After = data
		record.Mode = 0o600
		changes = append(changes, record)
	}
	return changes, nil
}
