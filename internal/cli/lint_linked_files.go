package cli

import (
	"errors"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// lintLinkedFiles flags each project file sync refuses to read because a
// link along it leads outside the project, into a Git folder, or to a
// file Git ignores (LINT053, error). It reads the instructions files, then renders each selected
// built-in target as sync does, so the readers are sync's own: a file a
// new reader takes is reported with no change here. A target stops at
// its first refused file, as sync does. A file several targets or
// readers take is reported once, and the finding never holds its text.
func lintLinkedFiles(cfg *config.Config, targets []string, b spec.Bundle) []lintFinding {
	if cfg == nil {
		return nil
	}
	var out []lintFinding
	seen := map[string]bool{}
	add := func(err error) {
		refusal, ok := errors.AsType[*config.LinkRefusal](err)
		if !ok || refusal.Path == "" {
			return
		}
		path := cleanRelPath(refusal.Path)
		message := strings.TrimPrefix(refusal.Error(), "refusing to read "+refusal.Path+": ")
		if !seen[path] {
			seen[path] = true
			out = append(out, lintFinding{
				Code: "LINT053", Severity: lintError, Path: path,
				Message: message + "; sync stops for every tool until this is fixed",
			})
		}
	}
	_, err := refusedInstructions(".")
	add(err)
	builtin := adapters.Names()
	for _, target := range targets {
		// An external adapter is a program sync runs, not a reader of
		// project files, so lint does not start it.
		if !contains(builtin, target) {
			continue
		}
		adapter, err := adapters.Resolve(target)
		if err != nil {
			continue
		}
		_, err = captureAdapterFiles(adapters.NewSession(adapters.DiscardNotes), adapter, b, cfg)
		add(err)
	}
	return out
}

// linkRefused reports whether err is a read lintLinkedFiles reports.
func linkRefused(err error) bool {
	refusal, ok := errors.AsType[*config.LinkRefusal](err)
	return ok && refusal.Path != ""
}
