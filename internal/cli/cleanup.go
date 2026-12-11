package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// newCleanupCmd builds `agnostic-ai cleanup`. With no flags it removes
// `.bak` files left by `sync --backup` (currently the only cleanup
// mode). `--backups` stays as an explicit opt-in for scripts that want
// the legacy flag form; it has no effect on behavior today. When more
// cleanup modes ship in the future, a bare `cleanup` may opt into
// running every mode while the explicit `--backups` flag continues to
// scope cleanup to .bak removal.
func newCleanupCmd() *cobra.Command {
	var (
		backups bool
		dryRun  bool
	)
	cmd := &cobra.Command{
		Use:   "cleanup",
		Args:  cobra.NoArgs,
		Short: "Remove .bak backups left by `sync --backup`.",
		Long: `cleanup removes housekeeping leftovers from previous agnostic-ai runs.

Today only .bak cleanup is supported. It removes the ` + "`<path>.bak`" + ` backups
that ` + "`sync --backup`" + ` writes, scoped to the paths the configured adapters
emit plus the entry-point files (CLAUDE.md, AGENTS.md, ...), and the
recorded backups of outputs sync has since removed. Unrelated
.bak files (vim backups, manual saves, other tools) are never touched.

Pair with --dry-run to preview the deletions without touching disk.`,
		Example: `  # Preview which .bak files would be removed
  agnostic-ai cleanup --dry-run

  # Remove the .bak backups sync --backup wrote (no flag needed)
  agnostic-ai cleanup

  # Explicit form for scripts that prefer to spell the mode out
  agnostic-ai cleanup --backups`,
		RunE: func(cmd *cobra.Command, args []string) error {
			_ = backups
			if err := refuseUserSource(".", userHomeSpecsRemedy); err != nil {
				return err
			}
			if err := checkSpecFolderForLock("."); err != nil {
				return err
			}
			if dryRun {
				if err := checkProjectLockPath("."); err != nil {
					return err
				}
				readLedger(".").WarnNewer()
			} else {
				// Not acquireLedgerLock: cleanup leaves .gitignore alone.
				lock, err := openProjectLock(".", "cleanup")
				if err != nil {
					return err
				}
				defer func() { _ = lock.Close() }()
				if err := readLedger(".").RefuseNewer(); err != nil {
					return err
				}
			}
			return runCleanupBackupsWithRequirements(".", dryRun, requirementsFor(cmd), outputFor(cmd))
		},
	}
	cmd.Flags().BoolVar(&backups, "backups", false, "Explicit form of the default cleanup mode (.bak removal). Kept for scripts; a bare cleanup does the same thing today.")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Report intended deletions without touching disk")
	addProjectOnlyScopeFlag(cmd, "user-level sync keeps no .bak files unless you pass --backup, and those are yours to remove")
	return cmd
}

// runCleanupBackups removes (or lists) the `.bak` backups `sync --backup`
// would have written: one per emitted adapter file plus per entry-point
// file. Scoping to the sync-owned set is the whole point: a blind `*.bak`
// sweep destroys unrelated user backups (#390). Backups that are absent are
// skipped silently.
func runCleanupBackupsWithRequirements(root string, dryRun bool, requirements requirementOptions, out runOutput) error {
	cfg, b, err := loadProjectWithRequirements(root, requirements, out)
	if err != nil {
		return err
	}
	baks, err := syncBackupPaths(cfg, b)
	if err != nil {
		return err
	}
	var removed, listed int
	for _, bak := range baks {
		if _, err := os.Stat(bak); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", bak, err)
		}
		if dryRun {
			out.Summaryf("  would remove %s\n", term.Printable(bak))
			listed++
			continue
		}
		if err := os.Remove(bak); err != nil {
			return fmt.Errorf("remove %s: %w", bak, err)
		}
		out.Verbosef("  removed %s\n", term.Printable(bak))
		removed++
	}
	if dryRun {
		out.Summaryf("cleanup: %d .bak file%s would be removed (dry-run)\n", listed, english.Plural(listed))
	} else {
		out.Summaryf("cleanup: removed %d .bak file%s\n", removed, english.Plural(removed))
	}
	return nil
}

// syncBackupPaths returns the `<path>.bak` paths `sync --backup` creates:
// one per emitted adapter file plus per entry-point file, and the recorded
// ones of removed outputs, deduplicated. The emitted set is captured the
// same way check and revert compute it, so cleanup only ever targets
// sync-written backups, never unrelated *.bak.
func syncBackupPaths(cfg *config.Config, b spec.Bundle) ([]string, error) {
	seen := map[string]bool{}
	// A file under the source folders is the user's: sync writes no
	// backup there, so a .bak beside one is theirs too.
	inSource := sourceTree(cfg)
	var out []string
	add := func(path string) {
		bak := path + ".bak"
		// A backup path the user lists under sync.unmanaged is theirs.
		if seen[bak] || inSource(path) || cfg.IsUnmanaged(bak) {
			return
		}
		seen[bak] = true
		out = append(out, bak)
	}
	sess := newProjectPredictingSession()
	for _, t := range cfg.Targets {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		sess.StartCapture()
		// dryRun=true: capture the paths without writing anything.
		if err := emitAdapter(sess, adapter, b, cfg, true); err != nil {
			sess.StopCapture()
			return nil, adapters.TargetError(t, err)
		}
		for _, f := range sess.StopCapture() {
			add(f.Path)
		}
	}
	for _, p := range generatedEntryPoints(cfg, cfg.Targets) {
		add(p)
	}
	// An output no spec generates now is in neither list, yet its
	// backup is still on disk. The state file records it.
	for _, p := range recordedBackupOutputs(cfg) {
		add(p)
	}
	return out, nil
}

// recordedBackupOutputs lists the outputs whose backup the state file
// records and that is still as sync wrote it. Whether the output itself
// is still on disk does not matter here: the backup is sync's either way.
func recordedBackupOutputs(cfg *config.Config) []string {
	var paths []string
	for bak, sum := range readStateFile(".").Backups {
		if !strings.HasSuffix(bak, ".bak") || filepath.IsAbs(bak) {
			continue
		}
		p := strings.TrimSuffix(bak, ".bak")
		clean := filepath.Clean(p)
		if clean == "." || !filealias.RelativePathBelow(clean) || cfg.IsUnmanaged(p) || underSymlinkedDir(p) {
			continue
		}
		if sum == "" || ledger.FileSum(bak) != sum {
			continue
		}
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths
}
