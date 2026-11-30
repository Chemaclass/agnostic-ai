package emit

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"sync"
)

// LegacyMove is a generated file at a legacy path that a real sync moves
// to Backup before it writes the new layout (see MigrateLegacyPath).
type LegacyMove struct {
	Target, Path, Backup string
}

var legacyMoves struct {
	mu   sync.Mutex
	on   bool
	list []LegacyMove
}

// PlanLegacyMoves collects, until the returned func runs, the legacy
// moves the capture passes find, with the backup name a real sync would
// pick. The func returns them in the order found, each once. One plan
// at a time.
func PlanLegacyMoves() (stop func() []LegacyMove) {
	legacyMoves.mu.Lock()
	legacyMoves.on, legacyMoves.list = true, nil
	legacyMoves.mu.Unlock()
	return func() []LegacyMove {
		legacyMoves.mu.Lock()
		defer legacyMoves.mu.Unlock()
		list := legacyMoves.list
		legacyMoves.on, legacyMoves.list = false, nil
		return list
	}
}

// planLegacyMove notes the move MigrateLegacyPath would make for
// legacyPath, when a plan is collecting. It checks what the move checks
// and picks the first backup name the move could claim, without
// writing.
func (s *Session) planLegacyMove(target, legacyPath string) {
	legacyMoves.mu.Lock()
	on := legacyMoves.on
	legacyMoves.mu.Unlock()
	if !on {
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
	legacyMoves.mu.Lock()
	defer legacyMoves.mu.Unlock()
	if !slices.Contains(legacyMoves.list, move) {
		legacyMoves.list = append(legacyMoves.list, move)
	}
}
