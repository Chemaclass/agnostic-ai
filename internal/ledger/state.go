package ledger

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

// SyncStateVersion identifies the on-disk schema of `.agnostic-ai/.sync-state`.
// Bumped to 2 when the per-sync output ledger (Outputs) was added, and to 3
// when OutputSums and Orphans were added, to 4 when SpecSums was added,
// to 5 when Unledgered was added, to 6 when Merged was added, and to 7
// when Merged covered Aider's YAML config.
// Readers tolerate older versions by treating missing fields as zero
// values, and refuse a newer one.
const SyncStateVersion = 7

// NewerLedgerError is a state file a newer release wrote. Its paths or
// claims may mean something this release misreads, and acting on them
// can strip merged keys or delete a file it believes it created.
type NewerLedgerError struct {
	path    string
	version int
}

func (e *NewerLedgerError) Error() string {
	return e.reason() + "; upgrade agnostic-ai with `agnostic-ai upgrade`, then run the command again"
}

func (e *NewerLedgerError) reason() string {
	return fmt.Sprintf("%s was written by a newer agnostic-ai (ledger version %d, this release reads up to %d)",
		filepath.ToSlash(e.path), e.version, SyncStateVersion)
}

type SyncStateFile struct {
	Version        int       `json:"version,omitempty"`
	SyncedAt       time.Time `json:"synced_at"`
	FilesChanged   int       `json:"files_changed"`
	WarningsDigest string    `json:"warnings_digest,omitempty"`
	// NotesDigest fingerprints the coverage notes from the previous
	// sync so the next run can sticky-suppress an unchanged set, the
	// same way WarningsDigest gates capability warnings.
	NotesDigest    string   `json:"notes_digest,omitempty"`
	WarningRecords []string `json:"warning_records,omitempty"`
	NoteRecords    []string `json:"note_records,omitempty"`
	// Outputs lists every file path the previous sync wrote (create or
	// update or skip), relative to the project root. The next sync uses
	// it to detect orphans: any path present in the prior ledger but
	// absent from the current write set is swept via the emit
	// session's RemoveGenerated. The header-guarded sweep skips
	// user-authored files. An empty list (older state files, or first
	// sync after upgrade) disables the sweep so projects without a
	// recorded baseline never lose files.
	Outputs []string `json:"outputs,omitempty"`
	// OutputSums maps each ledgered path to the sha256 of the bytes sync
	// wrote. The sweep removes a file without the provenance header only
	// while its bytes still match, so a hand-edited leftover survives
	// (#785), and `sync --check` reports a file whose bytes no longer
	// match as edited rather than out of date (#1270). Older state may
	// lack the sum of a file with the header; check reads such a file
	// as out of date.
	OutputSums map[string]string `json:"output_sums,omitempty"`
	// OutputTargets maps each ledgered path to the targets whose emit
	// wrote it, sorted; a shared file names every one. The plan and the
	// check count a removal on its writer when that is one target still
	// configured. A path with no entry predates the record.
	OutputTargets map[string][]string `json:"output_targets,omitempty"`
	// Orphans lists ledgered paths the last sync no longer emits but
	// could not remove (edited since, or no recorded sum). They stay in
	// Outputs so the next sync retries them, and `sync --check` and
	// `doctor` report them as drift while they remain on disk.
	Orphans []string `json:"orphans,omitempty"`
	// Unledgered lists leftovers a sync run without a prior ledger found
	// (unledgeredReport). No record proves sync wrote them, so they stay
	// out of Outputs and no sync removes them; `sync --check` and
	// `doctor` report them while they remain (#1354).
	Unledgered []string `json:"unledgered,omitempty"`
	// Merged records the ledgered JSON files sync merges into beside
	// keys it did not write. Once sync stops writing one, it takes out
	// only these keys instead of deleting the file (#1541).
	Merged map[string]MergedOutput `json:"merged,omitempty"`
	// SpecSums fingerprints each source spec and the merged config, so
	// the next sync can name which sources changed since this one.
	SpecSums map[string]string `json:"spec_sums,omitempty"`
	// SpecTargets lists the targets that emitted each spec in SpecSums.
	SpecTargets map[string][]string `json:"spec_targets,omitempty"`
	// SpecFileSums maps each spec file, slash-form and relative to the
	// project, to the sha256 of its raw bytes when sync rendered it or
	// import wrote it, so import can tell a spec a tool already reads
	// from one it would replace unseen (#1620).
	SpecFileSums map[string]SpecFileSum `json:"spec_file_sums,omitempty"`
	// ImportedFiles maps each tool an import read to the sha256 of every
	// file under its folders as the import found them, so the hints after
	// a later import can tell a file edited or added since. Sync carries
	// it as it is.
	ImportedFiles map[string]map[string]string `json:"imported_files,omitempty"`
	// ModelAliases records the id each vendor model alias resolved to,
	// by target, so the next sync can say when an upgrade moved one.
	ModelAliases map[string]map[string]string `json:"model_aliases,omitempty"`
	// Backups maps each `<path>.bak` sync made to the sum of its bytes, so
	// import can tell it from a skill's own asset while it is unchanged.
	Backups map[string]string `json:"backups,omitempty"`
	// Listed names the targets a sync has shown what they read. A project
	// whose first sync covered only some targets lists the others once
	// later; a project synced before this field lists none.
	// Written even when empty, so an empty list stays apart from a
	// ledger older than the field.
	Listed []string `json:"listed"`
	// PendingImports lists the tools `use` added to targets before their
	// own config was imported. A sync waits until `use` finishes them, so
	// it never writes over native config nothing has imported.
	PendingImports []string `json:"pending_imports,omitempty"`
}

// MergedOutput is what the ledger keeps about a JSON file sync merges
// into: the values it set there, and whether sync created the file.
// Unrecorded marks a file an older sync wrote before keys were recorded:
// it stays until `doctor --fix` removes it. Released holds this run's
// given-up key paths until ledgerMerged drops them; it is never stored,
// and neither is whether this run wrote the file merged or whole.
type MergedOutput struct {
	Keys       []adapters.MergedKey `json:"keys,omitempty"`
	Created    bool                 `json:"created,omitempty"`
	Unrecorded bool                 `json:"unrecorded,omitempty"`
	Released   [][]string           `json:"-"`
	WroteMerge bool                 `json:"-"`
	WroteWhole bool                 `json:"-"`
}

// SpecFileSum is the raw-bytes sum of one spec file and what put those
// bytes where a tool reads them: a sync that rendered the spec for
// Targets, or an import that wrote it from the own files of Sources.
type SpecFileSum struct {
	Sum     string   `json:"sum"`
	By      string   `json:"by"`
	Targets []string `json:"targets,omitempty"`
	Sources []string `json:"sources,omitempty"`
}

// Holders names the tools whose files the recorded bytes came from or
// went to.
func (r SpecFileSum) Holders() []string {
	if r.By == SpecSumByImport {
		return r.Sources
	}
	return r.Targets
}

const (
	SpecSumBySync   = "sync"
	SpecSumByImport = "import"
)
