package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/x/term"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
)

// This file holds the selection helpers
// shared by the default init flow and the first-sync target picker.
// The TTY-aware multi-mode entry point is selectTargetsForSync in
// sync_picker.go.

// allTargetNames returns just the canonical names of AllTargets.
func allTargetNames() []string {
	out := make([]string, len(importer.AllTargets))
	for i, t := range importer.AllTargets {
		out[i] = t.Name
	}
	return out
}

// errNoTargets is returned when a selection (interactive or piped)
// resolves to zero targets. Surfaced to the user with a clear message.
var errNoTargets = errors.New("no targets selected; rerun and pick at least one")

// parsePipedSelection takes a single line of comma-separated target
// names, trims whitespace around each entry, lowercases it, deduplicates
// while preserving canonical (AllTargets) order, and validates every
// name against AllTargets. An empty or whitespace-only line returns
// errNoTargets. An unknown name returns an error that suggests the
// closest name, or lists the valid names sorted when none is close.
func parsePipedSelection(line string) ([]string, error) {
	raw := strings.Split(strings.TrimSpace(line), ",")
	picked := make(map[string]bool, len(raw))
	for _, r := range raw {
		typed := strings.TrimSpace(r)
		if typed == "" {
			continue
		}
		name := strings.ToLower(typed)
		if !isKnownTarget(name) {
			if err := config.ClosedTargetError("", name, ""); err != nil {
				return nil, err
			}
			names := allTargetNames()
			if s := suggest.Name(name, names); s != "" {
				return nil, fmt.Errorf("unknown target %q (did you mean %s?)", typed, s)
			}
			slices.Sort(names)
			return nil, fmt.Errorf("unknown target %q (valid: %s)",
				typed, strings.Join(names, ", "))
		}
		picked[name] = true
	}
	if len(picked) == 0 {
		return nil, errNoTargets
	}
	return importer.FilterToCanonicalOrder(picked), nil
}

// isKnownTarget reports whether name matches any entry in AllTargets.
func isKnownTarget(name string) bool {
	for _, t := range importer.AllTargets {
		if t.Name == name {
			return true
		}
	}
	return false
}

// pickerKeyHint names the keys the target picker reads, so Enter on a
// fresh picker is not a guess.
const pickerKeyHint = "space to toggle, enter to confirm"

// newTargetPicker builds the target multi-select with the known names in
// picked pre-ticked. Options must be set before Value: huh ticks the
// options that match the bound value only when Value runs.
func newTargetPicker(picked *[]string) *huh.MultiSelect[string] {
	opts := make([]huh.Option[string], len(importer.AllTargets))
	for i, t := range importer.AllTargets {
		label := fmt.Sprintf("%-9s %s", t.Name, t.Desc)
		opts[i] = huh.NewOption(label, t.Name)
	}
	return huh.NewMultiSelect[string]().
		Title("Select targets to enable").
		Description(pickerKeyHint).
		Options(opts...).
		Value(picked)
}

// runInteractivePrompt drives the huh multi-select. It is glue around
// the third-party widget; behavior is verified manually rather than
// in unit tests. preselected names are pre-ticked on entry.
func runInteractivePrompt(preselected []string) ([]string, error) {
	picked := make([]string, 0, len(preselected))
	known := map[string]bool{}
	for _, n := range preselected {
		if !known[n] && isKnownTarget(n) {
			known[n] = true
			picked = append(picked, n)
		}
	}
	if err := newTargetPicker(&picked).Run(); err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return nil, errNoTargets
	}
	pickedSet := make(map[string]bool, len(picked))
	for _, n := range picked {
		pickedSet[n] = true
	}
	return importer.FilterToCanonicalOrder(pickedSet), nil
}

// promptGitignoreEnable asks whether sync should git-ignore the files it
// generates, naming what each answer costs a teammate who clones the
// repository. Without a terminal it returns the default, true.
func promptGitignoreEnable(in io.Reader) (bool, error) {
	if !stdinIsTerminal(in) {
		return true, nil
	}
	picked := true
	form := huh.NewConfirm().
		Title("Ignore generated files (CLAUDE.md, AGENTS.md, ...) in .gitignore?").
		Description("Ignore: Git holds only the specs (.agnostic-ai/, agnostic-ai.yaml), and every teammate runs agnostic-ai sync after cloning.\n" +
			"Commit: a clone works without the tool; add agnostic-ai sync --check to CI to keep them current.").
		Affirmative("Ignore them").
		Negative("Commit them").
		Value(&picked)
	if err := form.Run(); err != nil {
		return false, err
	}
	return picked, nil
}

// stdinIsTerminal reports whether in is a terminal a prompt can read.
func stdinIsTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

// detectExistingTargets returns the canonical-ordered subset of
// AllTargets whose marker paths exist under root. Used by `init` to
// pre-tick CLIs the user already has configured. Not every detected
// target has an importer, so import paths read DetectImportSources.
func detectExistingTargets(root string) []string {
	return importer.DetectExistingTargetsWithAccess(root, projectfs.Access{})
}

// regularFileInside reports whether path resolves, through any symlinks,
// to a regular file inside root. Both sides are made absolute first:
// callers pass root ".", and a link may be absolute.
func regularFileInside(root, path string) bool {
	return projectfs.RegularFileInsideWithAccess(root, path, projectfs.Access{})
}
