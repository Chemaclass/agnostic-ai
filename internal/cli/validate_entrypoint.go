package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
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
		named := "refusing to read " + filepath.Join(root, filepath.FromSlash(rel)) + ": "
		return []validationIssue{{Path: rel, Message: strings.TrimPrefix(err.Error(), named)}}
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
		case contains(builtin, name):
			if adapters.EntryPointPath(cfg, name) == "" || adapters.LegacyRulesFileOwnsEntryPoint(cfg, name) {
				msg = fmt.Sprintf("target %q reads no entry-point file; the ::target block reaches no file", name)
			}
		case !contains(cfg.Targets, name):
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

// refusedInstructions returns the first instructions file of the project
// at root that sync refuses to read because of where its links lead,
// with the refusal.
func refusedInstructions(root string) (string, error) {
	for _, rel := range []string{adapters.AgnosticEntryPointPath, adapters.ProjectLocalEntryPointPath} {
		_, err := adapters.ReadInstructionsFile(root, rel)
		if _, refused := errors.AsType[*config.LinkRefusal](err); refused {
			return rel, err
		}
	}
	return "", nil
}
