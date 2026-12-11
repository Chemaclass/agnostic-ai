package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// noTargetsKept reports whether cfg lists no target, in which case sync,
// watch and the drift reports keep every generated file: an empty list is
// more often a half-saved config than a request to delete everything
// (#2952). --allow-empty-targets lifts it.
func noTargetsKept(cfg *config.Config) bool { return cfg != nil && len(cfg.Targets) == 0 }

const emptyTargetsWarning = "targets lists no tool; keeping files until it does (run `agnostic-ai sync --allow-empty-targets` to remove them)"

func warnEmptyTargets(w io.Writer) {
	_, _ = fmt.Fprintf(w, "  %s %s\n", term.Bang(w), emptyTargetsWarning)
}

// warnEmptyTargetsIgnoring is warnEmptyTargets for a run that named
// targets with -t, which an empty list also skips.
func warnEmptyTargetsIgnoring(w io.Writer) {
	_, _ = fmt.Fprintf(w, "  %s %s; ignoring -t\n", term.Bang(w), emptyTargetsWarning)
}

// inSpecsFolder reports whether path, with either separator, is the
// project's .agnostic-ai folder or under it.
func inSpecsFolder(path string) bool {
	slash := filepath.ToSlash(path)
	return slash == ".agnostic-ai" || strings.HasPrefix(slash, ".agnostic-ai/")
}

// generatedFilesKept reports whether the last sync recorded a file that is
// still on disk, apart from the project's own .agnostic-ai folder. With an empty targets list sync keeps these files, so
// --check cannot say they are current.
func generatedFilesKept(cfg *config.Config, ledger ledger.LedgerSnapshot) bool {
	for _, p := range ledger.State.Outputs {
		if inSpecsFolder(p) {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	if ledger.Missing() {
		all := cfg.WithAdditionalTargets(adapters.Names()...)
		rep := unledgeredReport(all, nil, ledger.State, true, func(p string) bool {
			fi, err := os.Lstat(p)
			return err == nil && fi.Mode().IsRegular() && !cfg.IsUnmanaged(p)
		})
		return rep.hasDrift()
	}
	return false
}

// emptyTargetsRemovals is the ledger report of each file a sync with
// --allow-empty-targets removes, so a dry run can name them. reports
// hold what the run still writes for targets named with -t. Shared
// skill links are listed too: the sweep removes them, but they are not
// regular files.
func emptyTargetsRemovals(cfg *config.Config, ledger ledger.LedgerSnapshot, reports []driftReport, links map[string]bool, keepEdits bool) driftReport {
	if ledger.Missing() {
		return driftReport{Target: ledgerReport}
	}
	// Keyed like the ledger, with the OS path separator.
	emitted := map[string]bool{}
	for _, r := range reports {
		for _, list := range [][]adapters.CapturedFile{r.Current, r.Missing, r.Stale, r.Edited} {
			for _, f := range list {
				emitted[f.Path] = true
			}
		}
	}
	state := ledger.State
	rep := ledgerLeftovers(state, strandedFile(cfg, emitted, state))
	for _, p := range state.Outputs {
		if emitted[p] || links[p] || cfg.IsUnmanaged(p) {
			continue
		}
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			rep.Leftover = append(rep.Leftover, p)
		}
	}
	// --keep-edits keeps an output edited since the last sync.
	if keepEdits {
		rep.Leftover = slices.DeleteFunc(rep.Leftover, func(p string) bool {
			if editedSince(p, state.OutputSums[p]) {
				rep.Orphaned = append(rep.Orphaned, p)
				return true
			}
			return false
		})
	}
	slices.Sort(rep.Leftover)
	return rep
}

// plannedSkillLinks lists the shared skill links a run of targets
// writes, which it relinks rather than removes.
func plannedSkillLinks(cfg *config.Config, b spec.Bundle, targets []string) (map[string]bool, error) {
	links := map[string]bool{}
	if !cfg.Sync.SharedSkills {
		return links, nil
	}
	shared, err := planSharedSkills(cfg, newTargetRenders(cfg, b, adapters.DiscardNotes), targets)
	if err != nil {
		return nil, err
	}
	for _, l := range shared.links {
		links[l.path] = true
	}
	return links, nil
}

func errEmptyTargetsCheck() error {
	return errs.Coded(errs.CodeEmptyTargets, "targets lists no tool and generated files remain; add a tool to targets, or run `agnostic-ai sync --allow-empty-targets` to remove them")
}

// writeEmptyTargetsJSON answers `sync --json` for an empty targets list.
func writeEmptyTargetsJSON(cmd *cobra.Command, command string, failed bool) error {
	out := jsonOutput{Version: "1", Command: command}
	if failed {
		out.addError(errEmptyTargetsCheck())
	}
	return writeIndentedJSON(cmd, syncJSONOutput{
		out.forOutput(),
		syncDrops{
			Warnings: []dropRecord{{Target: "agnostic-ai", Message: emptyTargetsWarning, Suggestion: "agnostic-ai sync --allow-empty-targets"}},
			Notes:    []dropRecord{},
		},
	})
}
