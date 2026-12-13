package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

const envNoUpdateCheck = "AGNOSTIC_AI_NO_UPDATE_CHECK"
const envUpgradeInProgress = "AGNOSTIC_AI_UPGRADE_IN_PROGRESS"

type upgradeOffer = companionapp.Offer

type guidedUpgradeDeps struct {
	manualInstall func(string, string) string
	check         func(string) (upgradeOffer, error)
	project       func() (string, error)
	install       func(io.Writer, string, string) (string, error)
	run           func(string, string, []string, io.Writer) (string, error)
}

// guidedRequiresArgs make the updated binary raise requires and the
// schema URL, so a fix to that rewrite applies in the upgrade that
// ships it rather than one upgrade later. Older binaries send these
// exact arguments to newer ones, so never rename or remove them.
var guidedRequiresArgs = []string{"upgrade", "--requires", "--guided"}

// guidedUpgradeEligible and guidedUpgradeRunDeps are what the RunE
// wrapper asks before a command runs; tests replace them.
var (
	guidedUpgradeEligible = automaticUpgradeEligible
	guidedUpgradeRunDeps  = defaultGuidedUpgradeDeps
)

// guidedUpgradeEachRun offers the guided upgrade at the start of every
// RunE. A command's flag checks run in PreRunE, before this, so a flag
// mistake fails before anything is asked or installed.
func guidedUpgradeEachRun(cmd *cobra.Command) {
	if run := cmd.RunE; run != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			if guidedUpgradeEligible(c, runningVersion) {
				handled, err := runGuidedUpgrade(c, runningVersion, guidedUpgradeRunDeps())
				if handled || err != nil {
					// Project flag checks may already have loaded temporary builtins.
					return errors.Join(err, cleanupBuiltinLayers())
				}
			}
			return run(c, args)
		}
	}
	for _, sub := range cmd.Commands() {
		guidedUpgradeEachRun(sub)
	}
}

func automaticUpgradeEligible(cmd *cobra.Command, version string) bool {
	out, ok := cmd.OutOrStdout().(*os.File)
	interactive := stdinIsTerminal(cmd.InOrStdin()) && ok && term.IsTerminal(out.Fd())
	return automaticUpgradeAllowed(cmd, version, interactive)
}

func automaticUpgradeAllowed(cmd *cobra.Command, version string, interactive bool) bool {
	if !companionapp.StableRelease(version) || os.Getenv(envNoUpdateCheck) != "" || os.Getenv(envUpgradeInProgress) != "" || os.Getenv("CI") != "" || os.Getenv("AGNOSTIC_AI_TARGET") != "" {
		return false
	}
	for c := cmd; c != nil; c = c.Parent() {
		switch c.Name() {
		case "t3", "hook", "handoff", "project", "install-hook", "lsp", "completion", "upgrade", "update", "use":
			return false
		}
	}
	for _, name := range []string{"quiet", "json", "global", "watch", "check", "dry-run", "plan", "list"} {
		if f := cmd.Flags().Lookup(name); f != nil && f.Value.String() == "true" {
			return false
		}
	}
	if cmd.CommandPath() == "agnostic-ai conversations catalog" || userScopeSet(cmd) {
		return false
	}
	if f := cmd.Flags().Lookup("format"); f != nil && f.Value.String() == "json" {
		return false
	}
	return interactive
}

func defaultGuidedUpgradeDeps() guidedUpgradeDeps {
	return guidedUpgradeDeps{
		check:         companionapp.CachedUpgradeOffer,
		manualInstall: guidedNPMUpgradeHint,
		project: func() (string, error) {
			if err := refuseUserSource(".", "upgrade user specs separately"); err != nil {
				return "", nil
			}
			path, _, err := config.ResolveConfigPath(".")
			if err != nil {
				return "", nil
			}
			root, err := filepath.Abs(filepath.Dir(path))
			if err != nil {
				return "", fmt.Errorf("resolve project root: %w", err)
			}
			if err := validateGuidedProjectConfigs(root); err != nil {
				return "", err
			}
			return root, nil
		},
		install: func(out io.Writer, current, latest string) (string, error) {
			info, err := detectUpgradeInstallation(current)
			if err != nil {
				return "", err
			}
			info.Latest = latest
			deps := defaultUpgradeDeps()
			deps.detect = func(string) (upgradeInfo, error) { return info, nil }
			err = runUpgradeWithDeps(out, false, "", current, deps)
			return info.updatedCLIPath(), err
		},
		run: runUpdatedBinary,
	}
}

func runUpdatedBinary(path, root string, args []string, out io.Writer) (string, error) {
	cmd := exec.Command(path, args...)
	cmd.Dir = root
	cmd.Stdin = os.Stdin
	cmd.Env = append(os.Environ(), envUpgradeInProgress+"=1", envNoUpdateCheck+"=1")
	var captured bytes.Buffer
	cmd.Stdout = io.MultiWriter(out, &captured)
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return captured.String(), fmt.Errorf("%s %s: %w", path, strings.Join(args, " "), err)
	}
	return captured.String(), nil
}

func runGuidedUpgrade(cmd *cobra.Command, current string, deps guidedUpgradeDeps) (bool, error) {
	offer, err := deps.check(current)
	if err != nil || !companionapp.NewerStableRelease(offer.Latest, current) {
		return false, nil
	}
	root, err := deps.project()
	out := cmd.OutOrStdout()
	if err != nil {
		_, _ = fmt.Fprintf(out, "Automatic project upgrade skipped: %v. Continuing your requested command.\n", err)
		return false, nil
	}
	if deps.manualInstall != nil {
		if hint := deps.manualInstall(root, offer.Latest); hint != "" {
			_, _ = fmt.Fprintf(out, "Update available: %s -> %s\n%s\nContinuing your requested command.\n", strings.TrimPrefix(current, "v"), offer.Latest, hint)
			return false, nil
		}
	}
	_, _ = fmt.Fprintf(out, "Update available: %s -> %s\nRelease guidance: %s/tag/v%s\n", strings.TrimPrefix(current, "v"), offer.Latest, releasesHTMLURL, offer.Latest)
	_, _ = fmt.Fprint(out, "Update now? [Y/n] ")
	input, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil {
		return false, nil
	}
	answer := strings.ToLower(strings.TrimSpace(input))
	if answer != "" && answer != "y" && answer != "yes" {
		return false, nil
	}
	path, err := deps.install(out, current, offer.Latest)
	if err != nil {
		var companionErr *companionUpgradeError
		if !errors.As(err, &companionErr) {
			return true, fmt.Errorf("guided upgrade installation failed; project migrations did not start. Run agnostic-ai upgrade to retry: %w", err)
		}
		_, _ = fmt.Fprintln(out, companionErr)
	}
	reported, actual, err := reportedCLIVersion(deps.run, path)
	if err != nil || reported == "" || !versionsEqual(reported, offer.Latest) {
		if err == nil {
			err = fmt.Errorf("installed version is %q, expected %s", strings.TrimSpace(actual), offer.Latest)
		}
		return true, fmt.Errorf("verify updated executable; project changes did not start. Check agnostic-ai upgrade --check: %w", err)
	}
	if root != "" {
		_, _ = fmt.Fprintf(out, "\nRunning: agnostic-ai %s\n", strings.Join(guidedRequiresArgs, " "))
		if _, err := deps.run(path, root, guidedRequiresArgs, out); err != nil {
			return true, fmt.Errorf("agnostic-ai %s is installed, but this project's requires and schema could not be updated; project migrations did not start. Resolve the reported project or config problem, then run agnostic-ai upgrade --requires, agnostic-ai migrate --dry-run, agnostic-ai migrate, agnostic-ai sync, and agnostic-ai sync --check in %s: %w", offer.Latest, root, err)
		}
		for _, args := range [][]string{{"migrate", "--dry-run"}, {"migrate"}, {"sync"}, {"sync", "--check"}} {
			_, _ = fmt.Fprintf(out, "\nRunning: agnostic-ai %s\n", strings.Join(args, " "))
			if _, err := deps.run(path, root, args, out); err != nil {
				return true, fmt.Errorf("guided upgrade stopped at %s. agnostic-ai %s is installed and this project accepts it, and any requires change was printed above. Resolve the reported problem, then run migrate, sync, and sync --check in %s: %w", strings.Join(args, " "), offer.Latest, root, err)
			}
		}
	}
	_, _ = fmt.Fprintln(out, "\nUpgrade complete. Review any migration skips above. Rerun your original command.")
	return true, nil
}

// reportedCLIVersion runs the CLI at path with --version and returns the
// last field of what it printed, empty when it printed nothing, and the
// whole output.
func reportedCLIVersion(run func(path, root string, args []string, out io.Writer) (string, error), path string) (version, raw string, err error) {
	raw, err = run(path, "", []string{"--version"}, io.Discard)
	fields := strings.Fields(raw)
	if len(fields) > 0 {
		version = fields[len(fields)-1]
	}
	return version, raw, err
}
