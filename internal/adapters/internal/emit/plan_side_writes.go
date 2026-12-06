package emit

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/gitexclude"
)

// LegacyMove is a generated file at a legacy path that a real sync moves
// to Backup before it writes the new layout (see MigrateLegacyPath).
type LegacyMove struct {
	Target, Path, Backup string
}

// ValueBackup is a JSON file a real sync saves as Backup before a merge
// writes a spec's value over one the user wrote (see
// saveReplacedHandValue). Backup is "" when `<Path>.bak` already exists,
// so the value is not saved.
type ValueBackup struct {
	Path, Backup string
}

// SideWrites are the writes a real sync makes that capture skips.
type SideWrites struct {
	Moves        []LegacyMove
	ValueBackups []ValueBackup
	// GitExclusions are the info/exclude patterns a real sync adds.
	GitExclusions []string
}

var sideWrites struct {
	mu   sync.Mutex
	on   bool
	plan SideWrites
}

// PlanSideWrites collects, until the returned func runs, the writes the
// capture passes skip but a real sync makes, each decided as the real
// write decides it. The func returns them in the order found, each
// once. One plan at a time.
func PlanSideWrites() (stop func() SideWrites) {
	sideWrites.mu.Lock()
	sideWrites.on, sideWrites.plan = true, SideWrites{}
	sideWrites.mu.Unlock()
	return func() SideWrites {
		sideWrites.mu.Lock()
		defer sideWrites.mu.Unlock()
		plan := sideWrites.plan
		sideWrites.on, sideWrites.plan = false, SideWrites{}
		return plan
	}
}

func planningSideWrites() bool {
	sideWrites.mu.Lock()
	defer sideWrites.mu.Unlock()
	return sideWrites.on
}

// planLegacyMove notes the move MigrateLegacyPath would make for
// legacyPath, when a plan is collecting. It checks what the move checks
// and picks the first backup name the move could claim, without
// writing.
func (s *Session) planLegacyMove(target, legacyPath string) {
	if !planningSideWrites() {
		return
	}
	data, err := os.ReadFile(legacyPath)
	if err != nil || !bytes.Contains(data, []byte(ProvenanceMarker)) || s.skipUnmanaged(legacyPath) {
		return
	}
	backup := ""
	for i := range maxUntrackedBackupAttempts {
		candidate := legacyPath + ".bak"
		if i > 0 {
			candidate = fmt.Sprintf("%s.%d", candidate, i)
		}
		if s.IsUnmanaged(candidate) {
			continue
		}
		// The move claims the name exclusively, so anything there takes it.
		if _, err := os.Lstat(candidate); err != nil {
			backup = candidate
			break
		}
	}
	move := LegacyMove{Target: target, Path: legacyPath, Backup: backup}
	sideWrites.mu.Lock()
	defer sideWrites.mu.Unlock()
	if !slices.Contains(sideWrites.plan.Moves, move) {
		sideWrites.plan.Moves = append(sideWrites.plan.Moves, move)
	}
}

// planValueBackup notes the backup saveReplacedHandValue would make of
// path, when a plan is collecting, without writing.
func (s *Session) planValueBackup(path string) {
	if !planningSideWrites() || s.skipUnmanaged(path) {
		return
	}
	backup := path + ".bak"
	// The backup claims the name exclusively, so anything there takes it.
	if _, err := os.Lstat(backup); err == nil {
		backup = ""
	}
	entry := ValueBackup{Path: path, Backup: backup}
	sideWrites.mu.Lock()
	defer sideWrites.mu.Unlock()
	if !slices.ContainsFunc(sideWrites.plan.ValueBackups, func(v ValueBackup) bool { return v.Path == path }) {
		sideWrites.plan.ValueBackups = append(sideWrites.plan.ValueBackups, entry)
	}
}

// PlanGitExclusion notes, when a plan is collecting, the pattern a real
// sync passes to ExcludeFromGit where capture skips the call, and returns
// the error that call would return for want of permission on the
// project's info/exclude.
func PlanGitExclusion(pattern string) error {
	sideWrites.mu.Lock()
	on := sideWrites.on
	if on && !slices.Contains(sideWrites.plan.GitExclusions, pattern) {
		sideWrites.plan.GitExclusions = append(sideWrites.plan.GitExclusions, pattern)
	}
	sideWrites.mu.Unlock()
	if !on {
		return nil
	}
	project, err := ProjectAbs(".")
	if err != nil {
		return nil
	}
	path, ok := GitExcludePathIn(project)
	if !ok {
		return nil
	}
	return gitexclude.CheckUpdate(path, func(content string) string {
		updated, _ := WithGitExclusion([]byte(content), pattern)
		return string(updated)
	})
}
