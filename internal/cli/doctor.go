package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// knownCLIBinaries maps target name to the binary expected on PATH.
var knownCLIBinaries = map[string]string{
	"aider":    "aider",
	"amp":      "amp",
	"claude":   "claude",
	"codex":    "codex",
	"gemini":   "gemini",
	"warp":     "warp",
	"zed":      "zed",
	"opencode": "opencode",
}

// installedCLITargets returns the targets whose binary is on PATH, in
// canonical order.
func installedCLITargets() []string {
	found := map[string]bool{}
	for target, bin := range knownCLIBinaries {
		if _, err := exec.LookPath(bin); err == nil {
			found[target] = true
		}
	}
	return filterToCanonicalOrder(found)
}

// reportInstalledCLIs prints which known AI CLI tools are present on PATH.
func reportInstalledCLIs(cmd *cobra.Command) {
	cmd.Println()
	cmd.Println("Installed AI CLIs:")
	any := false
	for _, target := range slices.Sorted(maps.Keys(knownCLIBinaries)) {
		path, err := exec.LookPath(knownCLIBinaries[target])
		if err != nil {
			continue
		}
		cmd.Printf("  ✓ %s → %s\n", target, path)
		any = true
	}
	if !any {
		cmd.Println("  (none found on PATH)")
	}
}

// reportUnsupportedKinds prints any spec kinds that no enabled target supports,
// using the same logic as lintOrphanKinds in validate but formatted for doctor.
// A kind whose spec lint already reports as LINT004 is left to "Spec
// health", so one finding prints once, with the severity lint gives it.
func reportUnsupportedKinds(cmd *cobra.Command, cfg *config.Config, b spec.Bundle, lint []lintFinding) {
	var issues []validationIssue
kinds:
	for _, i := range lintOrphanKinds(b, cfg.Targets, projectKindSupport(cfg)) {
		for _, f := range lint {
			if f.Code == "LINT004" && f.Path == i.Path {
				continue kinds
			}
		}
		issues = append(issues, i)
	}
	if len(issues) == 0 {
		return
	}
	cmd.Println()
	cmd.Println("Unsupported spec kinds:")
	for _, i := range issues {
		cmd.Printf("  ✗ %s: %s\n", i.Path, i.Message)
	}
}

// reportSpecHealth prints the spec kinds no enabled target supports that
// lint does not report, then the findings `lint` reports for the project,
// then the accepted coverage note count, and returns the findings.
func reportSpecHealth(cmd *cobra.Command, scope checkScope) ([]lintFinding, error) {
	findings, accepted, err := lintScopeReport(scope)
	reportUnsupportedKinds(cmd, scope.cfg, scope.bundle, findings)
	if err != nil {
		return nil, err
	}
	if verbosity >= levelDefault {
		defer reportAcceptedCoverageNotes(cmd, scope.cfg, accepted)
	}
	section := newDoctorSection(cmd, "Spec health:")
	if len(findings) == 0 {
		section.passf("  ✓ no lint findings\n")
		return nil, nil
	}
	section.open()
	for _, f := range findings {
		mark := "!"
		if f.Severity == lintError {
			mark = "✗"
		}
		cmd.Printf("  %s %s\n", mark, f)
	}
	errorCount, warnCount := countSeverity(findings, lintError), countSeverity(findings, lintWarn)
	cmd.Printf("  %d finding%s: %d error%s, %d warning%s\n",
		len(findings), plural(len(findings)), errorCount, plural(errorCount), warnCount, plural(warnCount))
	return findings, nil
}

// lintErrorsErr fails doctor on error-severity lint findings. Warnings
// are shown but never fail it, as with `lint` without --strict.
func lintErrorsErr(findings []lintFinding) error {
	if n := countSeverity(findings, lintError); n > 0 {
		return fmt.Errorf("%d lint error%s in source specs. run `agnostic-ai lint` for details", n, plural(n))
	}
	return nil
}

var errDoctorNoConfig = errors.New("no config found")

// doctorNextStepInput is what doctor found, as its next step needs it.
type doctorNextStepInput struct {
	// drift means generated files differ from what sync would write.
	drift bool
	// manualOnly means the drift is scope documents in manual, which
	// neither sync nor doctor --fix removes.
	manualOnly bool
	manual     []string
	// fixOnly means the drift is nested CLAUDE.md copies, which only
	// doctor --fix removes.
	fixOnly bool
	// handWritten means sync's guard stops on a file it did not write,
	// so neither sync nor doctor --fix reconciles yet.
	handWritten bool
	// configErr is why the config failed to load, if it did.
	configErr    error
	lintFindings int
	hookFindings int
	unmanaged    int
	// unmanagedUnchecked means the unmanaged config scan could not run.
	unmanagedUnchecked bool
	// requiresUnchecked means this build could not check `requires`.
	requiresUnchecked bool
	packaging         int
	mergedHookSpecs   int
	// mcpCommands and mcpEnv count MCP servers whose command is not on
	// PATH and whose `${NAME}` is unset. Both are machine state: they
	// never fail doctor, but they are not "all checks passed" either.
	mcpCommands int
	mcpEnv      int
	// skillOverrides counts Claude settings files that turn a synced
	// skill off or hold a value Claude Code rejects.
	skillOverrides int
	// unloadableRules and brokenRefs count what the opt-in
	// --check-globs and --check-references found.
	unloadableRules int
	brokenRefs      int
	// cloneSetup holds the ignored files a clone or cloud agent starts
	// without: advice that never fails doctor.
	cloneSetup cloneSetupReport
}

// clean reports whether no check found anything to act on.
func (in doctorNextStepInput) clean() bool {
	return !in.drift && in.lintFindings == 0 && in.hookFindings == 0 && in.unmanaged == 0 && !in.unmanagedUnchecked &&
		in.packaging == 0 && in.mergedHookSpecs == 0 && in.mcpCommands == 0 && in.mcpEnv == 0 &&
		in.unloadableRules == 0 && in.brokenRefs == 0 && in.skillOverrides == 0 && in.cloneSetup.findings() == 0
}

// doctorNextStep prints what to do next, one line per check that found
// something, in the order to act on them.
func doctorNextStep(cmd *cobra.Command, in doctorNextStepInput) {
	// --quiet prints findings only, and a clean run has none.
	if in.configErr == nil && in.clean() && !in.requiresUnchecked && verbosity < levelDefault {
		return
	}
	cmd.Println()
	cmd.Println("Next step:")
	if errors.Is(in.configErr, errDoctorNoConfig) {
		if dir, ok := enclosingWorkingProject(); ok {
			cmd.Println("  Run agnostic-ai doctor from the project folder " + dir)
			return
		}
		cmd.Println("  No agnostic-ai.yaml found. Run: agnostic-ai init")
		return
	}
	if in.configErr != nil {
		if entry, ok := errs.Lookup(errs.CodeOf(in.configErr)); ok && entry.Fix != "" {
			cmd.Println("  " + entry.Fix)
			return
		}
		cmd.Println("  Fix the config error above, then run: agnostic-ai doctor")
		return
	}
	switch {
	case in.handWritten:
		cmd.Println("  Keep or replace the hand-written file named above, then run: agnostic-ai sync")
	case in.drift && in.manualOnly:
		cmd.Println("  Delete " + manualRemovalAdvice(in.manual) + ".")
	case in.drift && in.fixOnly:
		cmd.Println("  Remove what a rule already holds: agnostic-ai doctor --fix")
	case in.drift:
		cmd.Println("  Emit missing or stale files: agnostic-ai sync")
		cmd.Println("  Or reconcile in place:       agnostic-ai doctor --fix")
	}
	if in.unmanaged > 0 {
		cmd.Println("  Adopt the unmanaged config listed above with its → command, or list it under sync.unmanaged")
	}
	if in.unmanagedUnchecked {
		cmd.Println("  Fix what stopped the unmanaged config check, as listed above, then run: agnostic-ai doctor")
	}
	if in.lintFindings > 0 {
		cmd.Println("  Review spec findings: agnostic-ai lint")
	}
	if in.unloadableRules > 0 {
		cmd.Println("  Fix or remove each rule whose globs match no file, as listed above")
	}
	if in.brokenRefs > 0 {
		cmd.Println("  Add the missing skill files or correct the links listed above, then run: agnostic-ai sync")
	}
	if in.mcpCommands > 0 {
		cmd.Println("  Install the MCP server commands missing from PATH, as listed above")
	}
	if in.mcpEnv > 0 {
		cmd.Println("  Export the variables the MCP servers read before starting a tool, as listed above")
	}
	if in.skillOverrides > 0 {
		cmd.Println("  Review the Claude skill overrides listed above, or clear the local ones: agnostic-ai doctor --fix")
	}
	if in.hookFindings > 0 {
		cmd.Println("  Review Codex hook status: open /hooks in Codex")
	}
	if in.packaging > 0 {
		cmd.Println("  Review packaging ignore coverage before publishing.")
	}
	if in.mergedHookSpecs > 0 {
		cmd.Println("  Delete the Claude hook specs listed above, run: agnostic-ai sync, then: agnostic-ai import claude")
	}
	if in.cloneSetup.Stale {
		cmd.Println("  Regenerate ignored files after each pull and branch switch: agnostic-ai install-hook --post-checkout")
	}
	if len(in.cloneSetup.Cloud) > 0 {
		cmd.Println("  Commit the root instruction files cloud agents read, as listed above")
	}
	// An unchecked requires fails nothing, but it is no clean verdict.
	const unchecked = "The version requirement was not checked on this build; use a release build to check it."
	switch {
	case in.requiresUnchecked && in.clean():
		cmd.Println("  The checks that ran passed. " + unchecked)
	case in.requiresUnchecked:
		cmd.Println("  " + unchecked)
	case in.clean():
		cmd.Println("  All checks passed. Nothing to do.")
	}
}

// newDoctorMCPCmd is the `doctor mcp` subcommand that runs only the MCP
// command-resolution check.
func newDoctorMCPCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Check that each MCP server's command is on PATH and its ${NAME} references are set.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, b, err := loadProject(".")
			if err != nil {
				return err
			}
			_ = reportMCPCommandResolution(cmd, cfg, b, nil)
			_ = reportMCPUnsetEnvRefs(cmd, cfg, b, nil)
			return nil
		},
	}
}

// newDoctorConfigCmd is the `doctor config` subcommand that validates config.
func newDoctorConfigCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "config",
		Short: "Validate agnostic-ai.yaml schema and report any issues.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := loadValidConfig(".")
			if err != nil {
				return err
			}
			if cfg.Version < 1 {
				cmd.PrintErrln("config: version field missing or zero")
				return errors.New("config invalid")
			}
			cmd.Printf("✓ config valid (version %d, %d target%s)\n", cfg.Version, len(cfg.Targets), plural(len(cfg.Targets)))
			return nil
		},
	}
}

// newDoctorInstallCmd is the `doctor install` subcommand that reports which
// AI CLI tools are installed.
func newDoctorInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Report which AI CLI tools are present on PATH.",
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.Println("AI CLI installation check:")
			found := 0
			for _, target := range slices.Sorted(maps.Keys(knownCLIBinaries)) {
				bin := knownCLIBinaries[target]
				path, err := exec.LookPath(bin)
				if err != nil {
					cmd.Printf("  — %s (%s) not found\n", target, bin)
					continue
				}
				cmd.Printf("  ✓ %s → %s\n", target, path)
				found++
			}
			cmd.Printf("\n%d / %d known CLIs installed\n", found, len(knownCLIBinaries))
			return nil
		},
	}
}

// doctorConfigOK reports whether agnostic-ai.yaml or the legacy agnostic.config.yaml exists.
func doctorConfigOK() bool {
	_, _, err := config.ResolveConfigPath(".")
	return err == nil
}

// enclosingWorkingProject returns the project folder above the working
// directory, if any.
func enclosingWorkingProject() (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	return enclosingProject(cwd)
}
