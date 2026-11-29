package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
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

func runUpgradeRequires() error {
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
	noteCollapsedRequires(changed)
	if cfg, _, err := loadValidConfig("."); err == nil && noTargetsKept(cfg) {
		warnEmptyTargets(os.Stderr)
	} else if err := runSyncOnce(".", nil, false, false, "", 0); err != nil {
		return fmt.Errorf("sync after reconciling requires to %s: %w", version, err)
	}
	if len(changed) == 0 {
		summaryf("%s project requires and schema already use agnostic-ai %s\n", tick(), version)
	} else {
		paths := make([]string, 0, len(changed))
		for _, c := range changed {
			paths = append(paths, c.Path)
		}
		summaryf("%s adopted agnostic-ai %s in %s\n", tick(), version, strings.Join(paths, ", "))
	}
	if hint := pendingMigrationHint(projectMigrationScope(".")); hint != "" {
		summaryf("%s %s\n", bang(), hint)
	}
	return nil
}

// noteCollapsedRequires names each range that adopting a release turned
// into a minimum, since the user wrote its upper bound on purpose.
func noteCollapsedRequires(changed []config.RequiresChange) {
	for _, c := range changed {
		if c.Collapsed() {
			summaryf("%s %s: requires %q became %q, a minimum without an upper bound\n", bang(), c.Path, c.From, c.To)
		}
	}
}

func installedReleaseVersion() (string, error) {
	if release, ok := stableReleaseVersion(runningVersion); ok {
		return release, nil
	}
	return "", fmt.Errorf("upgrade --requires needs a stable installed release; this build is %q; install a stable release (agnostic-ai upgrade), or edit %s by hand", runningVersion, requiresEditTarget("."))
}

// requiresEditTarget names what to edit to change requires by hand: the
// local override when it sets requires, since it wins, else the config
// file the project has. It names no file when it cannot tell, because a
// wrong name would have the user create a file that shadows the real one.
func requiresEditTarget(root string) string {
	const unknown = "the requires value in your project config"
	base, _, err := config.ResolveConfigPath(root)
	if err != nil {
		return unknown
	}
	data, err := os.ReadFile(filepath.Join(root, config.LocalOverrideFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return "requires in " + filepath.Base(base)
	}
	var local struct {
		Requires string `yaml:"requires"`
	}
	if err != nil || yaml.Unmarshal(data, &local) != nil {
		return unknown
	}
	if local.Requires != "" {
		return "requires in " + config.LocalOverrideFileName
	}
	return "requires in " + filepath.Base(base)
}

// runUpgradeRequiresGuided is the guided upgrade's requires step, run by
// the updated binary in the project root. It only raises requires and
// the schema URL; the guided upgrade migrates and syncs afterwards.
func runUpgradeRequiresGuided() error {
	version, err := installedReleaseVersion()
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve project root: %w", err)
	}
	return reconcileGuidedRequires(root, version)
}

// reconcileGuidedRequires raises requires and the schema URL in root
// under the project lock, after checking that every config layer stays
// inside the project.
func reconcileGuidedRequires(root, version string) error {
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
		if rel, inside := pathBelow(root, c.Path); inside {
			changed[i].Path = rel
		}
	}
	for _, c := range changed {
		switch {
		case c.From == c.To || c.Collapsed():
			// noteCollapsedRequires reports a collapsed range.
		case c.From == "":
			summaryf("%s %s: requires is now %q\n", tick(), c.Path, c.To)
		default:
			summaryf("%s %s: requires %q is now %q\n", tick(), c.Path, c.From, c.To)
		}
	}
	noteCollapsedRequires(changed)
	return nil
}
