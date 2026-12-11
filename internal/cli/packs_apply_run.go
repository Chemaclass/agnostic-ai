package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

func runPackApply(cmd *cobra.Command, request packApplyRequest) error {
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get current directory: %w", err)
	}
	if !request.remove {
		if err := refuseConfiguredPackApply(root); err != nil {
			return err
		}
	}
	anchored, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("%s: %w", root, err)
	}
	defer func() { _ = anchored.Close() }()
	records, err := readAppliedPacks(anchored)
	if err != nil {
		return err
	}
	plan := packApplyPlan{
		root: anchored, otherPacks: records, files: map[string]*filetxn.Change{}, removeDirs: map[string]os.FileInfo{},
	}
	var targets []string
	if request.remove {
		if err := plan.prepareRemove(request.source, root); err != nil {
			return err
		}
	} else {
		targets, err = preparePackAdd(cmd, root, &plan, request)
		if err != nil {
			return err
		}
	}
	changes, err := plan.changes()
	if err != nil {
		return err
	}
	if request.remove && len(changes) != 0 {
		if err := refuseSyncOwnedPackChanges(root, anchored, changes); err != nil {
			return err
		}
	}
	if request.dryRun && len(changes) != 0 {
		if err := checkPackApplyLockPath(anchored); err != nil {
			return err
		}
	}
	if !request.dryRun && len(changes) != 0 {
		if err := publishPackApply(cmd, root, &plan, changes, request.remove); err != nil {
			return err
		}
	}
	if !request.json && !request.dryRun && outputFor(cmd).Verbosity < levelDefault {
		return nil
	}
	return printPackApply(cmd.OutOrStdout(), request, plan, targets)
}

func refuseConfiguredPackApply(root string) error {
	for _, name := range []string{config.ConfigFileName, config.LegacyConfigFileName} {
		path := filepath.Join(root, name)
		if _, err := os.Lstat(path); err == nil {
			return errs.Coded(errs.CodeFlagConflict, "%s already configures this project; use `agnostic-ai packs add <source>` followed by `agnostic-ai sync`", name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

func (plan *packApplyPlan) selectPack(name, sourceID string) error {
	plan.name = name
	plan.current = plan.otherPacks[name]
	delete(plan.otherPacks, name)
	if plan.current.before.Info() != nil && sourceID != plan.current.state.SourceID {
		return fmt.Errorf("pack %s is already applied from a different source", name)
	}
	plan.record = plan.current.state
	plan.record.MCPs = slices.Clone(plan.record.MCPs)
	plan.record.Skills = slices.Clone(plan.record.Skills)
	if plan.current.before.Info() == nil {
		plan.record = appliedPack{Version: appliedPackVersion, SourceID: sourceID}
	}
	return nil
}

func (plan *packApplyPlan) prepareRemove(source, root string) error {
	name, id, err := packApplySourceIdentity(source, root)
	if validatePackName(source) == nil {
		if existing, ok := plan.otherPacks[source]; ok {
			name, id, err = source, existing.state.SourceID, nil
		}
	}
	if err != nil {
		return err
	}
	if err := plan.selectPack(name, id); err != nil {
		return err
	}
	if err := plan.removeMCPs(); err != nil {
		return err
	}
	return plan.removeSkills()
}

func preparePackAdd(cmd *cobra.Command, root string, plan *packApplyPlan, request packApplyRequest) (targets []string, resultErr error) {
	targets = slices.Clone(request.targets)
	if len(targets) == 0 {
		targets = detectExistingTargets(root)
	}
	if len(targets) == 0 {
		return nil, errs.Coded(errs.CodeFlagConflict, "no tools detected; pass `--targets claude,codex,cursor`")
	}
	slices.Sort(targets)
	targets = slices.Compact(targets)
	source, err := loadPackApplySource(cmd.Context(), request.source, root)
	if err != nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, source.close()) }()
	if err := plan.selectPack(source.name, source.sourceID); err != nil {
		return nil, err
	}
	pack := source.bundle
	missingCommands := pack.ResolveMCPCommandCandidates(root)
	if err := checkPackApplyLint(pack, targets); err != nil {
		return nil, err
	}
	for _, issue := range missingCommands {
		for _, entry := range pack.AuthoredMCPs() {
			if entry.Path != issue.Path {
				continue
			}
			for _, target := range targets {
				if entry.EmitsTo(target) {
					plan.actions = append(plan.actions, packApplyAction{Target: target, Name: entry.Name, Action: "skip", Reason: preview.RedactText(issue.Message)})
				}
			}
		}
	}
	cfg := &config.Config{Targets: targets}
	mcps, skills, skipped, err := renderPackApply(cfg, pack, targets)
	if err != nil {
		return nil, err
	}
	for _, item := range skipped {
		plan.actions = append(plan.actions, packApplyAction{Target: item.target, Path: item.path, Name: item.name, Action: "skip", Reason: item.reason})
	}
	for _, entry := range mcps {
		if err := plan.putMCP(entry, request.force); err != nil {
			return nil, err
		}
	}
	for _, skill := range skills {
		if err := plan.putSkill(skill); err != nil {
			return nil, err
		}
	}
	return targets, nil
}

func checkPackApplyLint(pack spec.Bundle, targets []string) error {
	var problems []error
	for _, finding := range collectLintFindings(targets, targetsSupportingKind, pack) {
		if finding.Severity == lintError {
			problems = append(problems, errors.New(preview.RedactText(finding.String())))
		}
	}
	return errors.Join(problems...)
}

func refuseSyncOwnedPackChanges(root string, anchored *os.Root, changes []filetxn.Change) error {
	path := ledger.StateFilePath(".")
	if _, err := filetxn.CaptureParents(anchored, []filetxn.Change{{Path: path}}); err != nil {
		return err
	}
	snapshot, err := filetxn.ReadSnapshotAt(anchored, path)
	if err != nil || snapshot.Info() == nil {
		return err
	}
	state, err := ledgerReader().DecodeLedger(root, path, snapshot.Data())
	if err != nil {
		return fmt.Errorf("%s: cannot check ownership before removing pack files: %w", path, err)
	}
	owned := map[string]bool{}
	for _, output := range state.Outputs {
		owned[config.ProjectPathKey(root, output)] = true
	}
	for output := range state.Merged {
		owned[config.ProjectPathKey(root, output)] = true
	}
	for _, change := range changes {
		if owned[config.ProjectPathKey(root, change.Path)] {
			return fmt.Errorf("%s: sync now owns this file; update the project specs and run sync", change.Path)
		}
	}
	return nil
}

func publishPackApply(cmd *cobra.Command, root string, plan *packApplyPlan, changes []filetxn.Change, removing bool) error {
	lock, err := openPackApplyLock(plan.root)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if removing {
		if err := refuseSyncOwnedPackChanges(root, plan.root, changes); err != nil {
			return err
		}
	}
	journal, err := filetxn.ApplyAt(root, plan.root, changes, func(path string) error {
		if err := cmd.Context().Err(); err != nil {
			return err
		}
		if !removing {
			if err := refuseConfiguredPackApply(root); err != nil {
				return err
			}
		}
		snapshot, err := filetxn.ReadSnapshotAt(plan.root, path)
		if err != nil {
			return err
		}
		return checkPackApplyWritable(path, snapshot)
	})
	if err != nil {
		if journal.Empty() {
			return err
		}
		_, rollbackErr := journal.Rollback(root)
		return errors.Join(err, rollbackErr)
	}
	if err := removeEmptyPackSkillDirs(plan.root, plan.removeDirs); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: pack entries removed; could not clean up an empty skill folder: %v\n", err)
	}
	return nil
}

func openPackApplyLock(root *os.Root) (*os.File, error) {
	path := filepath.Join(defaultBaseDir, projectLockName)
	if err := root.Mkdir(defaultBaseDir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	parent, err := root.Lstat(defaultBaseDir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	if err := packApplyLockDirError(parent); err != nil {
		return nil, err
	}
	dir, err := root.OpenRoot(defaultBaseDir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	defer func() { _ = dir.Close() }()
	opened, err := dir.Stat(".")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	if !os.SameFile(opened, parent) {
		return nil, fmt.Errorf("%s: lock directory changed while opening", defaultBaseDir)
	}
	before, err := dir.Lstat(projectLockName)
	if errors.Is(err, os.ErrNotExist) {
		file, err := dir.OpenFile(projectLockName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return holdPackApplyLock(dir, file, path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := packApplyLockFileError(path, before); err != nil {
		return nil, err
	}
	file, err := dir.OpenFile(projectLockName, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !os.SameFile(info, before) || settingsFileShared(info) != "" {
		_ = file.Close()
		return nil, fmt.Errorf("%s: lock file changed while opening", path)
	}
	return holdPackApplyLock(dir, file, path)
}

// checkPackApplyLockPath runs, for a preview, the checks openPackApplyLock
// runs on an existing lock path, without creating it. A lock another
// command holds does not stop a preview.
func checkPackApplyLockPath(root *os.Root) error {
	parent, err := root.Lstat(defaultBaseDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", defaultBaseDir, err)
	}
	if err := packApplyLockDirError(parent); err != nil {
		return err
	}
	path := filepath.Join(defaultBaseDir, projectLockName)
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return packApplyLockFileError(path, info)
}

func packApplyLockDirError(parent os.FileInfo) error {
	if !parent.IsDir() {
		return fmt.Errorf("%s: expected a real project directory", defaultBaseDir)
	}
	return nil
}

func packApplyLockFileError(path string, info os.FileInfo) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: expected a regular lock file", path)
	}
	if why := settingsFileShared(info); why != "" {
		return fmt.Errorf("%s: %s", path, why)
	}
	return nil
}

// holdPackApplyLock locks file, the lock file packs apply opened in dir,
// only while dir still holds it under its name.
func holdPackApplyLock(dir *os.Root, file *os.File, path string) (*os.File, error) {
	held, _, err := holdFreshProjectLock(file, path, "packs apply", func() (os.FileInfo, error) { return dir.Stat(projectLockName) })
	return held, err
}

func removeEmptyPackSkillDirs(root *os.Root, directories map[string]os.FileInfo) error {
	paths := make([]string, 0, len(directories))
	for path := range directories {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range slices.Backward(paths) {
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !info.IsDir() || !os.SameFile(info, directories[path]) {
			continue
		}
		folder, err := root.Open(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		entries, readErr := folder.Readdirnames(1)
		closeErr := folder.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) || closeErr != nil {
			return fmt.Errorf("%s: %w", path, errors.Join(readErr, closeErr))
		}
		if len(entries) != 0 {
			continue
		}
		if now, err := root.Lstat(path); err == nil && now.IsDir() && os.SameFile(now, info) {
			if err := root.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	return nil
}

type packApplyTargetReport struct {
	Target  string            `json:"target"`
	Files   []string          `json:"files"`
	Entries []packApplyAction `json:"entries"`
}

func printPackApply(out io.Writer, request packApplyRequest, plan packApplyPlan, targets []string) error {
	report := struct {
		Pack    string                  `json:"pack"`
		DryRun  bool                    `json:"dryRun"`
		Targets []packApplyTargetReport `json:"targets"`
	}{Pack: plan.name, DryRun: request.dryRun, Targets: []packApplyTargetReport{}}
	byTarget := map[string][]packApplyAction{}
	for _, target := range targets {
		byTarget[target] = []packApplyAction{}
	}
	for _, action := range plan.actions {
		byTarget[action.Target] = append(byTarget[action.Target], action)
	}
	names := make([]string, 0, len(byTarget))
	for target := range byTarget {
		names = append(names, target)
	}
	slices.Sort(names)
	for _, target := range names {
		files := []string{}
		for _, action := range byTarget[target] {
			if len(action.Files) != 0 {
				files = append(files, action.Files...)
			} else if action.Action == "add" || action.Action == "remove" || action.Action == "replace" {
				files = append(files, action.Path)
			}
		}
		slices.Sort(files)
		report.Targets = append(report.Targets, packApplyTargetReport{Target: target, Files: slices.Compact(files), Entries: byTarget[target]})
	}
	if request.json {
		return writeEscapedJSON(out, report)
	}
	prefix := "Pack"
	if request.dryRun {
		prefix = "Preview pack"
	}
	if _, err := fmt.Fprintf(out, "%s %s\n", prefix, plan.name); err != nil {
		return err
	}
	for _, target := range report.Targets {
		if err := printPackApplyTarget(out, target); err != nil {
			return err
		}
	}
	return nil
}

func printPackApplyTarget(out io.Writer, target packApplyTargetReport) error {
	if _, err := fmt.Fprintln(out, " "+target.Target); err != nil {
		return err
	}
	for _, entry := range target.Entries {
		parts := []string{entry.Action}
		for _, value := range []string{entry.Path, entry.Name, entry.Reason} {
			if value != "" {
				parts = append(parts, term.Printable(value))
			}
		}
		if entry.Command != "" {
			argv, err := json.Marshal(append([]string{entry.Command}, entry.Args...))
			if err != nil {
				return err
			}
			parts = append(parts, string(term.EscapeJSON(argv)))
		}
		if _, err := fmt.Fprintln(out, "   "+strings.Join(parts, " ")); err != nil {
			return err
		}
	}
	return nil
}
