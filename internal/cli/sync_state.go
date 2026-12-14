package cli

import (
	"errors"
	"maps"
	"path/filepath"
	"sync"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// syncLedger is the output footprint one sync persists to the state file.
type syncLedger struct {
	outputs []string
	sums    map[string]string
	writers map[string][]string
	orphans []string
	// unledgered lists the leftovers no ledger proves sync wrote.
	unledgered []string
	merged     map[string]ledger.MergedOutput
	// specSums is not part of the output footprint, but it is written
	// beside it so the next sync can diff sources against this one.
	specSums       map[string]string
	specTargets    map[string][]string
	specFileSums   map[string]ledger.SpecFileSum
	importedFiles  map[string]map[string]string
	modelAliases   map[string]map[string]string
	backups        map[string]string
	listed         []string
	warningRecords []string
	noteRecords    []string
}

// readStateFile loads the sync-state cache. A missing or corrupt file
// yields the zero value on purpose: the state is a self-healing cache the
// next sync rewrites, so an unreadable one means "no prior state" rather
// than a fatal error. Sync warns about a corrupt one.
func readStateFile(projectRoot string) ledger.SyncStateFile {
	return readLedger(projectRoot).State
}

func readStateFileWithAccess(projectRoot string, files projectfs.Access) ledger.SyncStateFile {
	return readLedgerWithAccess(projectRoot, files).State
}

var readStateBytes = projectfs.ReadWholeWithAccess

func ledgerReader() ledger.Reader {
	return ledger.Reader{ReadBytes: readStateBytes, Warn: ledgerWarnOut}
}

func readLedger(root string) ledger.LedgerSnapshot {
	return readLedgerWithAccess(root, projectfs.Access{})
}

func readLedgerWithAccess(root string, files projectfs.Access) ledger.LedgerSnapshot {
	return ledgerReader().ReadLedgerWithAccess(root, files)
}

func readStateFileStrictWithAccess(root string, files projectfs.Access) (ledger.SyncStateFile, error) {
	return ledgerReader().ReadStateFileStrictWithAccess(root, files)
}

// emitAdapter is the entry point every render and write here takes, so a
// test can count renders per target. A refusal names the spec file a
// pack chose, which is quoted here once for every caller.
var emitAdapter = func(sess *adapters.Session, a adapters.Adapter, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	noteHookEventsTargetLacks(sess.Notes(), a.Name(), b.Hooks, cfg)
	return quoteRefusalPath(adapters.EmitWithProvenance(sess, a, b, cfg, dryRun))
}

// A nil frame state masks outer snapshots while history changes directories.
type priorStateFrame struct {
	state    *ledger.SyncStateFile
	previous *priorStateFrame
	released bool
}

var heldState struct {
	sync.Mutex
	frame *priorStateFrame
}

// holdStateFile reads the state file under root once and serves the
// prior-key hooks from that copy until release runs. The state file
// lists every output, and a command that emits each spec alone asks the
// hooks on every emit. Only a command that never writes the state file
// may hold it; sync holds its own copy through holdPriorState.
func holdStateFile(root string) (release func()) {
	return holdState(readStateFile(root))
}

// holdPriorState serves the prior-key hooks from prev, the state file a
// sync pass read before its first write, until release runs. The pass
// writes the state file only after its last emit, so it must release
// before that write. The hooks read the working directory's state file,
// so a pass on another root holds nothing.
func holdPriorState(root string, prev ledger.SyncStateFile) (release func()) {
	if filepath.Clean(root) != "." {
		return func() {}
	}
	return holdState(prev)
}

func holdState(s ledger.SyncStateFile) (release func()) {
	return holdStateFrame(&s, false)
}

func holdCaptureState(s ledger.SyncStateFile) (release func()) {
	return holdStateFrame(&s, true)
}

func isolatePriorState() (release func()) {
	return holdStateFrame(nil, false)
}

func holdStateFrame(state *ledger.SyncStateFile, borrow bool) (release func()) {
	heldState.Lock()
	if borrow && heldState.frame != nil && heldState.frame.state != nil {
		heldState.Unlock()
		return func() {}
	}
	frame := &priorStateFrame{state: state, previous: heldState.frame}
	heldState.frame = frame
	heldState.Unlock()
	return func() {
		heldState.Lock()
		frame.released = true
		for heldState.frame != nil && heldState.frame.released {
			heldState.frame = heldState.frame.previous
		}
		heldState.Unlock()
	}
}

// priorStateFile is the held state file, or else the one on disk.
// Callers must not modify the result.
func priorStateFile() ledger.SyncStateFile {
	heldState.Lock()
	var held *ledger.SyncStateFile
	if heldState.frame != nil {
		held = heldState.frame.state
	}
	heldState.Unlock()
	if held != nil {
		return *held
	}
	return readStateFile(".")
}

// readStateFileStrict is readStateFile that reports a state file that
// exists but cannot be read or parsed, for a caller about to write it.
func readStateFileStrict(projectRoot string) (ledger.SyncStateFile, error) {
	return readStateFileStrictWithAccess(projectRoot, projectfs.Access{})
}

func writeStateFileWithAccess(projectRoot string, filesChanged int, warningsDigest, notesDigest string, footprint syncLedger, files projectfs.Access) error {
	return ledger.ReplaceStateFileWithAccess(projectRoot, ledger.SyncStateFile{
		Version:        ledger.SyncStateVersion,
		SyncedAt:       time.Now().UTC(),
		FilesChanged:   filesChanged,
		WarningsDigest: warningsDigest,
		NotesDigest:    notesDigest,
		WarningRecords: footprint.warningRecords,
		NoteRecords:    footprint.noteRecords,
		Outputs:        footprint.outputs,
		OutputSums:     footprint.sums,
		OutputTargets:  footprint.writers,
		Orphans:        footprint.orphans,
		Unledgered:     footprint.unledgered,
		Merged:         footprint.merged,
		SpecSums:       footprint.specSums,
		SpecTargets:    footprint.specTargets,
		SpecFileSums:   footprint.specFileSums,
		ImportedFiles:  footprint.importedFiles,
		ModelAliases:   footprint.modelAliases,
		Backups:        footprint.backups,
		Listed:         footprint.listed,
	}, files)
}

// recordOutputSums merges sums of files written outside a sync, such as
// by `doctor --fix`, into the state file, so the next check does not
// read them as hand edits. With no readable state file there is no
// ledger to update; the next sync writes one.
func recordOutputSums(projectRoot string, sums map[string]string) error {
	if len(sums) == 0 {
		return nil
	}
	p := ledger.StateFilePath(projectRoot)
	data, err := projectfs.ReadWhole(p)
	if err != nil {
		return nil
	}
	s, err := ledgerReader().DecodeLedger(projectRoot, p, data)
	if newer := new(ledger.NewerLedgerError); errors.As(err, &newer) {
		return err
	}
	if err != nil {
		return nil
	}
	if s.OutputSums == nil {
		s.OutputSums = map[string]string{}
	}
	maps.Copy(s.OutputSums, sums)
	return replaceStateFile(projectRoot, s)
}
