package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

func printUpgradeRequiresHint(out io.Writer, version string) {
	if err := refuseUserSource(".", ""); err != nil {
		return
	}
	cfg, sources, err := config.LoadWithSources(".")
	if err != nil {
		return
	}
	req, err := config.ParseRequirement(cfg.Requires)
	if err != nil || !req.Above(version) {
		return
	}
	_, _ = fmt.Fprintf(out, "\nProject config (%s) still requires agnostic-ai %s.\n", strings.Join(sources, " + "), req)
	_, _ = fmt.Fprintf(out, "Run `agnostic-ai upgrade --requires` to use installed agnostic-ai %s in this project.\n", strings.TrimPrefix(version, "v"))
	_, _ = fmt.Fprintln(out, "This updates requires and the schema URL, then runs sync.")
}

func runUpgradeRequires(outputs ...runOutput) error {
	return runUpgradeRequiresWithOptions(requirementOptions{}, outputs...)
}

func runUpgradeRequiresWithOptions(requirements requirementOptions, outputs ...runOutput) error {
	out := selectOutput(outputs)
	version, err := installedReleaseVersion()
	if err != nil {
		return err
	}
	if err := refuseUserSource(".", "edit its requires and schema by hand, then run `agnostic-ai sync --scope user`"); err != nil {
		return err
	}
	if _, _, err := config.ResolveConfigPath("."); err != nil {
		return err
	}
	if err := stopOnMissingPacks("."); err != nil {
		return err
	}
	if err := checkSpecFolderForLock("."); err != nil {
		return err
	}
	lock, err := acquireLedgerLock(".", "upgrade --requires")
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if _, _, err := config.LoadWithSources("."); err != nil {
		return err
	}
	changed, err := config.PersistRequires(".", version, schemaURL(version))
	if err != nil {
		return fmt.Errorf("reconcile requires: %w", err)
	}
	noteCollapsedRequires(changed, out)
	if cfg, _, err := loadValidConfigWithRequirements(".", requirements, out); err == nil && noTargetsKept(cfg) {
		warnEmptyTargets(os.Stderr)
	} else if err := runSyncOnceWithOptions(".", nil, syncRunOptions{output: out, requirements: requirements}); err != nil {
		return fmt.Errorf("sync after reconciling requires to %s: %w", version, err)
	}
	if len(changed) == 0 {
		out.Summaryf("%s project requires and schema already use agnostic-ai %s\n", out.Tick(), version)
	} else {
		paths := make([]string, 0, len(changed))
		for _, c := range changed {
			paths = append(paths, c.Path)
		}
		out.Summaryf("%s adopted agnostic-ai %s in %s\n", out.Tick(), version, strings.Join(paths, ", "))
	}
	if hint := pendingMigrationHint(projectMigrationScopeWithRequirements(".", requirements, out)); hint != "" {
		out.Summaryf("%s %s\n", out.Bang(), hint)
	}
	return nil
}

// noteCollapsedRequires names each range that adopting a release turned
// into a minimum, since the user wrote its upper bound on purpose.
func noteCollapsedRequires(changed []config.RequiresChange, outputs ...runOutput) {
	out := selectOutput(outputs)
	for _, c := range changed {
		if c.Collapsed() {
			out.Summaryf("%s %s: requires %q became %q, a minimum without an upper bound\n", out.Bang(), c.Path, c.From, c.To)
		}
	}
}

func installedReleaseVersion() (string, error) {
	if release, ok := companionapp.StableReleaseVersion(runningVersion); ok {
		return release, nil
	}
	return "", fmt.Errorf("upgrade --requires needs a stable installed release; this build is %q; install a stable release (agnostic-ai upgrade), or edit the requires value by hand in the project config, or in the local override when that sets it", runningVersion)
}

// runUpgradeRequiresGuided is the guided upgrade's requires step, run by
// the updated binary in the project root. It only raises requires and
// the schema URL; the guided upgrade migrates and syncs afterwards.
func runUpgradeRequiresGuided(outputs ...runOutput) error {
	version, err := installedReleaseVersion()
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve project root: %w", err)
	}
	return reconcileGuidedRequires(root, version, outputs...)
}

// reconcileGuidedRequires raises requires and the schema URL in root
// under the project lock, after checking that every config layer stays
// inside the project.
func reconcileGuidedRequires(root, version string, outputs ...runOutput) error {
	out := selectOutput(outputs)
	if err := validateGuidedProjectConfigs(root); err != nil {
		return err
	}
	lock, err := acquireLedgerLock(root, "guided upgrade")
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := validateGuidedProjectConfigs(root); err != nil {
		return err
	}
	changed, err := config.PersistRequires(root, version, schemaURL(version))
	if err != nil {
		return fmt.Errorf("reconcile requires and schema: %w", err)
	}
	for i, c := range changed {
		if rel, inside := filealias.PathBelow(root, c.Path); inside {
			changed[i].Path = rel
		}
	}
	for _, c := range changed {
		switch {
		case c.From == c.To || c.Collapsed():
			// noteCollapsedRequires reports a collapsed range.
		case c.From == "":
			out.Summaryf("%s %s: requires is now %q\n", out.Tick(), c.Path, c.To)
		default:
			out.Summaryf("%s %s: requires %q is now %q\n", out.Tick(), c.Path, c.From, c.To)
		}
	}
	noteCollapsedRequires(changed, out)
	return nil
}
