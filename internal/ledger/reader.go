package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// Reader's zero value reads regular files and warns on standard error.
type Reader struct {
	ReadBytes func(path string, files projectfs.Access) ([]byte, error)
	Warn      io.Writer
}

func (r Reader) readBytes(path string, files projectfs.Access) ([]byte, error) {
	if r.ReadBytes != nil {
		return r.ReadBytes(path, files)
	}
	return projectfs.ReadWholeWithAccess(path, files)
}

func (r Reader) warnOut() io.Writer {
	if r.Warn != nil {
		return r.Warn
	}
	return os.Stderr
}

func ReadStateFile(root string) SyncStateFile {
	return ReadStateFileWithAccess(root, projectfs.Access{})
}

func ReadStateFileWithAccess(root string, files projectfs.Access) SyncStateFile {
	return (Reader{}).ReadLedgerWithAccess(root, files).State
}

func ReadStateFileStrictWithAccess(root string, files projectfs.Access) (SyncStateFile, error) {
	return (Reader{}).ReadStateFileStrictWithAccess(root, files)
}

func StateFilePath(projectRoot string) string {
	return filepath.Join(projectRoot, ".agnostic-ai", ".sync-state")
}

// LedgerSnapshot is one read of the state file. The state file lists
// every output, so a sync or check reads it once and asks this copy.
// A file that does not parse keeps what decoded before the error.
type LedgerSnapshot struct {
	Path     string
	State    SyncStateFile
	absent   bool
	readErr  error
	ParseErr error
	reader   Reader
}

func (r Reader) ReadLedgerWithAccess(root string, files projectfs.Access) LedgerSnapshot {
	l := LedgerSnapshot{Path: StateFilePath(root), reader: r}
	if _, err := os.Lstat(l.Path); errors.Is(err, fs.ErrNotExist) {
		l.absent = true
		return l
	}
	data, err := r.readBytes(l.Path, files)
	if err != nil {
		l.readErr = projectfs.ReadError(l.Path, err)
		return l
	}
	l.State, l.ParseErr = r.DecodeLedger(root, l.Path, data)
	if newer := new(NewerLedgerError); errors.As(l.ParseErr, &newer) {
		l.readErr, l.ParseErr = l.ParseErr, nil
	}
	return l
}

// RefuseNewer stops a command that acts on a state file a newer release
// wrote.
func (l LedgerSnapshot) RefuseNewer() error {
	if newer := new(NewerLedgerError); errors.As(l.readErr, &newer) {
		return newer
	}
	return nil
}

// WarnNewer tells a command that only reports that a newer release
// wrote the state file, so the report may be wrong.
func (l LedgerSnapshot) WarnNewer() {
	if newer := new(NewerLedgerError); errors.As(l.readErr, &newer) {
		_, _ = fmt.Fprintf(l.reader.warnOut(), "warning: %s; this report may be wrong until you upgrade agnostic-ai with `agnostic-ai upgrade`\n", newer.reason())
	}
}

// DecodeLedger is every read of the state file: entries outside the
// project dropped, each path in the spelling the config's own paths get.
// A file that does not parse keeps what decoded before the error.
func (r Reader) DecodeLedger(root, path string, data []byte) (SyncStateFile, error) {
	var s SyncStateFile
	err := json.Unmarshal(data, &s)
	s.dropEscapingEntries(root, path, r.warnOut())
	if s.Version > SyncStateVersion {
		return s, &NewerLedgerError{path: path, version: s.Version}
	}
	s.mergeSpellings(root, config.CleanOutputPath)
	return s, err
}

// Missing reports whether the snapshot has a record of a sync.
func (l LedgerSnapshot) Missing() bool {
	return l.absent || l.readErr == nil && (l.ParseErr != nil || l.State.SyncedAt.IsZero())
}

// Workdir is the working directory's ledger, which the leftover scan
// and the shared-skills cleanup read whatever root a pass syncs.
func (l LedgerSnapshot) Workdir(root string, files projectfs.Access) LedgerSnapshot {
	if filepath.Clean(root) == "." {
		return l
	}
	return l.reader.ReadLedgerWithAccess(".", files)
}

// Unparsable reports a file that exists but does not parse.
func (l LedgerSnapshot) Unparsable() error {
	if l.absent || l.readErr != nil || l.ParseErr == nil {
		return nil
	}
	return fmt.Errorf("%s does not parse (%w)", filepath.ToSlash(l.Path), l.ParseErr)
}

// CheckError fails `sync --check` when it cannot read the ledger,
// which would otherwise hide every leftover the ledger listed.
func (l LedgerSnapshot) CheckError() error {
	if l.readErr != nil {
		return fmt.Errorf("read sync ledger: %w", l.readErr)
	}
	if err := l.Unparsable(); err != nil {
		return fmt.Errorf("%w; run agnostic-ai sync to rebuild the ledger", err)
	}
	return nil
}

// Warn tells the user sync treats a ledger that does not parse as missing.
func (l LedgerSnapshot) Warn(w io.Writer) {
	if err := l.Unparsable(); err != nil {
		_, _ = fmt.Fprintf(w, "! %v; treating the ledger as missing until a sync writes a new one\n", err)
	}
}

func (r Reader) ReadStateFileStrictWithAccess(projectRoot string, files projectfs.Access) (SyncStateFile, error) {
	p := StateFilePath(projectRoot)
	data, err := projectfs.ReadWholeWithAccess(p, files)
	if errors.Is(err, fs.ErrNotExist) {
		return SyncStateFile{}, nil
	}
	if err != nil {
		return SyncStateFile{}, fmt.Errorf("read %s: %w", p, err)
	}
	s, err := r.DecodeLedger(projectRoot, p, data)
	if newer := new(NewerLedgerError); errors.As(err, &newer) {
		return s, err
	}
	if err != nil {
		return s, fmt.Errorf("parse %s: %w", p, err)
	}
	return s, nil
}

// UnparsableLedger reports a state file that exists but does not parse,
// as a full disk or a stop mid-write leaves it. Such a ledger counts as
// missing and the next sync replaces it.
func (r Reader) UnparsableLedger(root string) error {
	return r.ReadLedgerWithAccess(root, projectfs.Access{}).Unparsable()
}
