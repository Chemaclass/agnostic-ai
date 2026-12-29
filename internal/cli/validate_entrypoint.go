package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// lintEntryPointFences flags ::target / ::targets names in
// .agnostic-ai/AGNOSTIC_AI.md whose block reaches no file: a name that
// matches no built-in or configured target (a typo drops the paragraph
// everywhere with no other signal), or a built-in target that reads no
// pointer entry point (cursor, or a target whose legacy rules-file is
// its own entry point). A configured name outside the registry is an external
// adapter and passes. A missing file is not an issue: sync seeds it on
// the first run.
func lintEntryPointFences(root string, cfg *config.Config) []validationIssue {
	if rel, err := refusedInstructions(root); err != nil {
		full := filepath.Join(root, filepath.FromSlash(rel))
		msg := strings.TrimPrefix(strings.TrimPrefix(err.Error(), "refusing to read "+full+": "), "read "+full+": ")
		return []validationIssue{{Path: rel, Message: msg}}
	}
	data, err := adapters.ReadInstructionsFile(root, adapters.AgnosticEntryPointPath)
	if err != nil {
		return nil
	}
	body := header.Strip(string(data))
	builtin := adapters.Names()
	var out []validationIssue
	for _, name := range spec.FenceTargets(body) {
		var msg string
		switch {
		case slices.Contains(builtin, name):
			if adapters.EntryPointPath(cfg, name) == "" || adapters.LegacyRulesFileOwnsEntryPoint(cfg, name) {
				msg = fmt.Sprintf("target %q reads no entry-point file; the ::target block reaches no file", name)
			}
		case config.ClosedTarget(name) != "":
			msg = config.ClosedTarget(name) + "; remove the ::target " + name + " block, which reaches no file"
		case !slices.Contains(cfg.Targets, name):
			msg = fmt.Sprintf("unknown target %q in ::target fence; the block reaches no file", name)
		}
		if msg == "" {
			continue
		}
		out = append(out, validationIssue{
			Path:    adapters.AgnosticEntryPointPath,
			Field:   "::target",
			Message: msg,
		})
	}
	return out
}

// lintOverlaySizes flags each overlay a target reads that sync refuses
// because it is over projectfs.MaxFileBytes, as the check of the
// instructions files does. It follows a link as sync does and reads sizes
// only, so it opens no file.
func lintOverlaySizes(root string) []validationIssue {
	var out []validationIssue
	dir := filepath.Join(root, agnosticOverlayDir)
	walkRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil
	}
	_ = filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && p != walkRoot {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, p)
		if err != nil || !overlayKnown(filepath.ToSlash(rel)) {
			return nil
		}
		if info, err := os.Stat(p); err == nil && projectfs.IsPipeOrDevice(info.Mode()) {
			out = append(out, validationIssue{Path: filepath.Join(dir, rel), Message: projectfs.ErrNotRegularFile.Error()})
		} else if err == nil && info.Mode().IsRegular() && info.Size() > projectfs.MaxFileBytes {
			err := &projectfs.FileTooLargeError{Size: info.Size(), Limit: projectfs.MaxFileBytes, Exact: true}
			out = append(out, validationIssue{Path: filepath.Join(dir, rel), Message: err.Error()})
		}
		return nil
	})
	return out
}

// refusedInstructions returns the first instructions file of the project
// at root that sync refuses to read, because of where its links lead,
// because it is no regular file or because it is too large, with the
// refusal.
func refusedInstructions(root string) (string, error) {
	for _, rel := range []string{adapters.AgnosticEntryPointPath, adapters.ProjectLocalEntryPointPath} {
		_, err := adapters.ReadInstructionsFile(root, rel)
		if _, refused := errors.AsType[*projectfs.LinkRefusal](err); refused {
			return rel, err
		}
		if _, big := errors.AsType[*projectfs.FileTooLargeError](err); big || errors.Is(err, projectfs.ErrNotRegularFile) {
			return rel, err
		}
	}
	return "", nil
}
