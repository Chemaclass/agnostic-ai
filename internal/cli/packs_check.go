package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

type packCheckFinding struct {
	Code     string       `json:"code,omitempty"`
	Severity lintSeverity `json:"severity"`
	Path     string       `json:"path"`
	Message  string       `json:"message"`
}

type packCheckEntry struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Files  []string `json:"files,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

type packCheckTarget struct {
	Target string           `json:"target"`
	Gets   []packCheckEntry `json:"gets"`
	Leaves []packCheckEntry `json:"leaves"`
}

type packCheckReport struct {
	Pack     string             `json:"pack"`
	Specs    int                `json:"specs"`
	Findings []packCheckFinding `json:"findings"`
	Targets  []packCheckTarget  `json:"targets"`
}

func newPacksCheckCmd() *cobra.Command {
	var targets []string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "check <folder>",
		Short: "Validate a pack folder and show what each tool gets from it.",
		Long: "Validate a local pack folder without a project: no agnostic-ai.yaml is needed, " +
			"and nothing is written to the folder or the current directory. It parses the specs " +
			"as validate does, reports the findings lint reports, then lists for every tool the " +
			"parts of the pack it would get from sync and the parts it would leave out, with the reason. " +
			"Exit code 1 on an error finding or when a link leaves the pack folder. " +
			"A pack's MCP commands and hooks are read, never run.",
		Example: `  agnostic-ai packs check ./agents-pack
  agnostic-ai packs check ./agents-pack --targets claude,cursor
  agnostic-ai packs check ./agents-pack --json`,
		Args: cobra.ExactArgs(1),
		PreRunE: func(_ *cobra.Command, _ []string) error {
			for _, target := range targets {
				if _, ok := adapters.Get(target); !ok {
					if err := config.ClosedTargetError("", target, ""); err != nil {
						return err
					}
					return errs.Coded(errs.CodeFlagConflict, "unknown target %q", safeText(target))
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			report, err := checkPackFolder(cmd.Context(), args[0], targets)
			if err != nil {
				// A file or folder name can hold a control character.
				return &plainError{msg: safeText(err.Error()), err: err}
			}
			if asJSON {
				if err := writeIndentedJSON(cmd, report); err != nil {
					return err
				}
			} else if outputFor(cmd).Verbosity >= levelDefault || report.errorCount() > 0 {
				printPackCheck(cmd.OutOrStdout(), report)
			}
			if n := report.errorCount(); n > 0 {
				return fmt.Errorf("pack check failed on %d error%s", n, english.Plural(n))
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&targets, "targets", nil, "Tool names separated by commas (default: every tool)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

func (r packCheckReport) errorCount() int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == lintError {
			n++
		}
	}
	return n
}

// checkPackFolder loads, lints and renders the pack in folder the way
// packs apply does, without a project. It reads the folder and writes
// nothing.
func checkPackFolder(ctx context.Context, folder string, targets []string) (packCheckReport, error) {
	var report packCheckReport
	source, err := packCheckSource(folder)
	if err != nil {
		return report, err
	}
	root, err := os.Getwd()
	if err != nil {
		return report, fmt.Errorf("get current directory: %w", err)
	}
	if err := checkPackFilesAreReadable(source); err != nil {
		return report, err
	}
	loaded, err := loadPackApplySource(ctx, source, root)
	if err != nil {
		return report, err
	}
	if len(targets) == 0 {
		targets = adapters.Names()
	} else {
		targets = slices.Compact(slices.Sorted(slices.Values(targets)))
	}
	pack := loaded.bundle
	// A command candidate that needs a file is looked up in the current
	// directory, as packs apply looks it up in the project.
	missing := pack.ResolveMCPCommandCandidates(root)
	// Paths are shown from the pack folder, as the user knows them.
	folder, err = filealias.RealAbs(source)
	if err != nil {
		return report, fmt.Errorf("open pack folder %s: %w", safeText(source), err)
	}
	report.Pack, report.Specs = safeText(loaded.name), len(pack.All())
	report.Findings = packCheckFindings(pack, targets, folder)
	report.Targets = renderPackCheck(pack, missing, targets, folder)
	return report, nil
}

// packCheckSource turns the argument into the absolute folder
// loadPackApplySource reads. Only a local folder is read: a bare name
// is a folder here, where packs apply takes it for a Git host.
func packCheckSource(arg string) (string, error) {
	path := arg
	if isLocalSource(arg) {
		path = localPath(arg)
	}
	if strings.ContainsAny(path, "\x00\r\n") || path == "" {
		return "", errs.Coded(errs.CodeFlagConflict, "packs check: expected a local pack folder")
	}
	info, err := os.Stat(path)
	if err != nil {
		// A Git source is not printed, since a token can ride in it.
		if strings.Contains(arg, "://") || strings.HasPrefix(arg, "git@") {
			return "", errors.New("packs check: the argument is a Git source, not a readable folder; packs check reads a local folder, so clone the repository first")
		}
		return "", fmt.Errorf("packs check: %s is not a readable folder: %w", safeText(arg), err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("packs check: %s is a file, not a pack folder", safeText(arg))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", safeText(arg), err)
	}
	return abs, nil
}

// checkPackFilesAreReadable stops on a file the loader would wait on or
// misread: a FIFO, a socket or a device, or a link that leads to one.
// A link leaving the folder is refused by the link rule that follows.
func checkPackFilesAreReadable(folder string) error {
	return filepath.WalkDir(folder, func(path string, _ os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return packPathError(path, walkErr)
		}
		err := checkPackEntry(path)
		if !errors.Is(err, errNotRegularEntry) {
			return nil
		}
		rel, relErr := filepath.Rel(folder, path)
		if relErr != nil {
			rel = path
		}
		return fmt.Errorf("%s %w, so the pack cannot be read", term.Printable(filepath.ToSlash(rel)), err)
	})
}

// packCheckFindings is every finding validate and lint report for the
// pack: the parse checks first, then lint. A validate issue that lint
// reports under the same code and path counts once.
func packCheckFindings(pack spec.Bundle, targets []string, folder string) []packCheckFinding {
	entries := pack.All()
	lint := collectLintFindings(targets, targetsSupportingKind, pack)
	seen := map[string]bool{}
	out := []packCheckFinding{}
	add := func(code, path, message string, severity lintSeverity) {
		finding := packCheckFinding{
			Code: code, Severity: severity, Path: packCheckPath(folder, path),
			Message: safeText(strings.ReplaceAll(preview.RedactText(message), folder+string(filepath.Separator), "")),
		}
		if finding.Path == "" {
			finding.Path = "."
		}
		key := finding.Path + "\x00" + finding.Message
		if !seen[key] {
			seen[key] = true
			out = append(out, finding)
		}
	}
	for _, f := range lint {
		add(f.Code, f.Path, f.Message, f.Severity)
	}
	issues := shadowedSpecIssues(pack)
	issues = append(issues, unparsedFrontmatterIssues(entries)...)
	issues = append(issues, lintEntries(entries)...)
	issues = append(issues, lintHookEvents(entries, targets)...)
	for _, issue := range issues {
		code := issue.Code
		if code == "" {
			code = issue.jsonCode
		}
		add(code, issue.Path, issue.Message, lintError)
	}
	return out
}

// packCheckPath shows a path inside the pack relative to it.
func packCheckPath(folder, path string) string {
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(folder, path); err == nil && filepath.IsLocal(rel) {
			path = rel
		}
	}
	return safeText(filepath.ToSlash(path))
}

// renderPackCheck renders each spec for each target in memory, as
// compare does, and sorts it into what the target gets and what it
// leaves out. The adapters give the reason: no table is kept here.
func renderPackCheck(pack spec.Bundle, missing []spec.MCPCommandCandidateIssue, targets []string, folder string) []packCheckTarget {
	show := func(text string) string {
		return safeText(strings.ReplaceAll(preview.RedactText(text), folder+string(filepath.Separator), ""))
	}
	var out []packCheckTarget
	for _, target := range targets {
		a, ok := adapters.Get(target)
		if !ok {
			continue
		}
		cfg := &config.Config{Targets: []string{target}}
		result := packCheckTarget{Target: target, Gets: []packCheckEntry{}, Leaves: []packCheckEntry{}}
		for _, entry := range pack.All() {
			item := packCheckEntry{Kind: string(entry.Kind), Name: safeText(entry.Name)}
			switch {
			case !entry.EmitsTo(target):
				item.Reason = "the spec's target filter skips " + target
			case !slices.Contains(a.Capabilities(), entry.Kind):
				item.Reason = fmt.Sprintf("%s has no native %s support", target, entry.Kind)
			default:
				files, notes, omitted, err := captureEntry(a, cfg, pack, target, entry, projectLedger{})
				switch {
				case err != nil:
					item.Reason = show("cannot render: " + err.Error())
				case omitted || len(files) == 0:
					item.Reason = show(noOutputResult(notes, entry.Kind, target).Reason)
				default:
					for _, f := range files {
						item.Files = append(item.Files, safeText(filepath.ToSlash(filepath.Clean(f.Path))))
					}
					slices.Sort(item.Files)
					item.Files = slices.Compact(item.Files)
				}
			}
			if item.Reason != "" {
				result.Leaves = append(result.Leaves, item)
				continue
			}
			result.Gets = append(result.Gets, item)
		}
		for _, issue := range missing {
			for _, entry := range pack.AuthoredMCPs() {
				if entry.Path == issue.Path && entry.EmitsTo(target) {
					result.Leaves = append(result.Leaves, packCheckEntry{
						Kind: string(spec.KindMCP), Name: safeText(entry.Name), Reason: show(issue.Message),
					})
				}
			}
		}
		out = append(out, result)
	}
	return out
}

func printPackCheck(w io.Writer, report packCheckReport) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
	p("Pack %s: %d spec%s\n", report.Pack, report.Specs, english.Plural(report.Specs))
	for _, f := range report.Findings {
		label := f.Code
		if label == "" {
			label = "validate"
		}
		p("  %s [%s] %s: %s\n", label, f.Severity, f.Path, f.Message)
	}
	if len(report.Findings) == 0 {
		p("No findings.\n")
	}
	for _, target := range report.Targets {
		p("\n%s\n", target.Target)
		if len(target.Gets) == 0 && len(target.Leaves) == 0 {
			p("  nothing to read\n")
		}
		for _, e := range target.Gets {
			p("  gets   %-8s %s  %s\n", e.Kind, e.Name, strings.Join(e.Files, ", "))
		}
		for _, e := range target.Leaves {
			p("  leaves %-8s %s  %s\n", e.Kind, e.Name, e.Reason)
		}
	}
}

// safeText replaces each control character, which could move the
// cursor or rewrite earlier output in a terminal, with a question mark.
func safeText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' || unicode.Is(unicode.Cf, r) {
			return '?'
		}
		return r
	}, text)
}
