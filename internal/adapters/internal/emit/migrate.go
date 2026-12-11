package emit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// MergeJSONFile reads the existing JSON or JSONC at path (when not in
// dry-run mode), sets every key in `keys` on the decoded document, and
// writes the merged result back to path. A missing or empty file starts
// from an empty document; a non-empty file that will not parse is an
// error, and nothing is written.
//
// Used by adapters that share a project-shared config file with other
// tooling (opencode.json `mcp`, `.amp/settings.json` `amp.mcpServers`)
// and need to overwrite only their managed keys without clobbering
// user-edited siblings. Capture mode (sync --check, doctor, status)
// still reads the existing file: the on-disk document is part input
// (the user's sibling keys), not a pure output, so the captured bytes
// must reflect what sync would write. Skipping the read reported false
// drift and let `doctor --fix` delete the user's keys (#465).
//
// Comments do not survive: the document is re-rendered from parsed
// values, so a JSONC input keeps every key and loses every comment.
// The user hears about that once, on the sync that drops them (#725).
func (s *Session) MergeJSONFile(path string, keys map[string]any, dryRun bool) error {
	return s.mergeJSONFile(path, keys, nil, nil, dryRun)
}

// MergeJSONFileNested merges the named object keys one level deep while
// replacing every other managed key. It is for settings objects where the
// adapter owns a portable child such as model.name but must preserve native
// sibling fields in the same object.
func (s *Session) MergeJSONFileNested(path string, keys map[string]any, nestedKeys []string, dryRun bool) error {
	nested := make(map[string]bool, len(nestedKeys))
	for _, key := range nestedKeys {
		nested[key] = true
	}
	return s.mergeJSONFile(path, keys, nested, nil, dryRun)
}

// RemoveJSONKey, as a key's value in a merge, deletes that key from the
// document instead of setting it.
var RemoveJSONKey any = removeJSONKey{}

type removeJSONKey struct{}

// ExistingJSONObject returns the top-level object at key in the JSON or
// JSONC document at path. A missing file or key, or a key that holds
// something else, yields nil.
func (s *Session) ExistingJSONObject(path, key string, dryRun bool) map[string]any {
	doc, err := s.readExistingJSON(path, dryRun)
	if err != nil {
		return nil
	}
	raw, found := doc.Get(key)
	if !found {
		return nil
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil
	}
	return object
}

// ExistingStrings returns the top-level string list at key in the JSON
// or JSONC document at path. A missing file or key yields nil.
func (s *Session) ExistingStrings(path, key string, dryRun bool) []string {
	doc, err := s.readExistingJSON(path, dryRun)
	if err != nil {
		return nil
	}
	raw, found := doc.Get(key)
	if !found {
		return nil
	}
	var list []any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	return StringSlice(list)
}

// ExistingNestedStrings returns the string list at <key>.<child> in the
// JSON or JSONC document at path. A missing file, key, or child yields
// nil. Adapters use it to carry a user's own list entries into a key
// they then rewrite, since the merge replaces a whole array.
func (s *Session) ExistingNestedStrings(path, key, child string, dryRun bool) []string {
	doc, err := s.readExistingJSON(path, dryRun)
	if err != nil {
		return nil
	}
	raw, found := doc.Get(key)
	if !found {
		return nil
	}
	parent := map[string]any{}
	if err := json.Unmarshal(raw, &parent); err != nil {
		return nil
	}
	return StringSlice(parent[child])
}

// orderedMergeKeys lists the keys of keys: those in order first, so a new
// file gets them in that order, then the rest sorted.
func orderedMergeKeys(keys map[string]any, order []string) []string {
	names := make([]string, 0, len(keys))
	for _, k := range order {
		if _, ok := keys[k]; ok && !slices.Contains(names, k) {
			names = append(names, k)
		}
	}
	var rest []string
	for k := range keys {
		if !slices.Contains(names, k) {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	return append(names, rest...)
}

func (s *Session) mergeJSONFile(path string, keys map[string]any, nested map[string]bool, order []string, dryRun bool) error {
	if s.skipUnmanaged(path) {
		return nil
	}
	doc, err := s.readExistingJSON(path, dryRun)
	if err != nil {
		return err
	}
	names := orderedMergeKeys(keys, order)
	var claims jsonMergeClaims
	for _, k := range names {
		value, kind, items, follows := mergeClaim(keys[k])
		if _, remove := value.(removeJSONKey); remove {
			doc.Delete(k)
			claims.released = append(claims.released, []string{k})
			continue
		}
		if kind == claimRetire {
			// A value no spec produces that sync wrote and the user has
			// not edited since goes in this write, not a later one.
			if claim, ok := priorClaim(s.prior().MergedKeys(path), []string{k}); ok && claim.Items == nil && claim.Sum == follows {
				doc.Delete(k)
				claims.released = append(claims.released, []string{k})
				continue
			}
			kind = claimKeep
		}
		if children, ok := value.(orderedChildren); ok {
			// Claims move to the children, so a claim on the whole
			// object, as older versions made, goes.
			claims.released = append(claims.released, []string{k})
			existing := NewOrderedJSON()
			if raw, found := doc.Get(k); found && json.Unmarshal(raw, existing) != nil {
				existing = NewOrderedJSON()
			}
			for _, child := range children.order {
				childValue, childKind, childItems, childFollows := mergeClaim(children.values[child])
				if _, remove := childValue.(removeJSONKey); remove {
					existing.Delete(child)
					claims.released = append(claims.released, []string{k, child})
					continue
				}
				if err := existing.Set(child, childValue); err != nil {
					return fmt.Errorf("marshal %s key %s.%s: %w", path, k, child, err)
				}
				claims.record([]string{k, child}, childKind, childItems, childFollows)
			}
			if len(existing.Keys()) == 0 {
				doc.Delete(k)
				claims.released = append(claims.released, []string{k})
				continue
			}
			if err := doc.Set(k, existing); err != nil {
				return fmt.Errorf("marshal %s key %s: %w", path, k, err)
			}
			continue
		}
		if entries, ok := value.(entriesJSONValue); ok {
			merged, claimed, err := s.mergeJSONEntries(path, doc, k, entries)
			if err != nil {
				return err
			}
			// Claims move to the entries, so a claim on the whole map, or
			// on an entry that left, goes.
			claims.released = append(claims.released, []string{k})
			for _, entryPath := range claimed {
				claims.owned = append(claims.owned, MergedKey{Path: entryPath})
			}
			if err := doc.Set(k, merged); err != nil {
				return fmt.Errorf("marshal %s key %s: %w", path, k, err)
			}
			continue
		}
		incoming, isObject := value.(map[string]any)
		if nested[k] && isObject && kind == claimWhole {
			if err := s.mergeNestedJSONKey(path, doc, k, incoming, &claims); err != nil {
				return err
			}
			continue
		}
		claims.record([]string{k}, kind, items, follows)
		claims.recordWithin([]string{k}, keys[k])
		if err := doc.Set(k, value); err != nil {
			return fmt.Errorf("marshal %s key %s: %w", path, k, err)
		}
	}
	claims.released = append(claims.released, s.dropStaleJSONClaims(path, doc, keys, nested)...)
	raw, err := MarshalJSONIndent(doc)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	if claims.replacedHandValue {
		if err := s.saveReplacedHandValue(path, dryRun); err != nil {
			return err
		}
	}
	return s.WriteMergedJSON(path, string(raw)+"\n", claims.owned, claims.released, dryRun)
}

type jsonMergeClaims struct {
	owned             []MergedKey
	released          [][]string
	replacedHandValue bool
}

func (claims *jsonMergeClaims) record(path []string, kind mergeClaimKind, items []string, follows string) {
	switch kind {
	case claimWhole, claimItems:
		claims.owned = append(claims.owned, MergedKey{Path: path, Items: items})
	case claimEntries:
		claims.released = append(claims.released, path)
		for _, entry := range items {
			claims.owned = append(claims.owned, MergedKey{Path: append(slices.Clone(path), entry)})
		}
	case claimFollow:
		claims.owned = append(claims.owned, MergedKey{Path: path, Follows: follows})
	case claimNothing:
		claims.released = append(claims.released, path)
	}
}

// recordWithin records what sync added inside a value it just claimed
// whole at path (ClaimedJSONWithEntries).
func (claims *jsonMergeClaims) recordWithin(path []string, raw any) {
	within, ok := raw.(claimedWithin)
	if !ok || len(claims.owned) == 0 {
		return
	}
	if within.entries != nil {
		claims.released = append(claims.released, path)
	}
	for _, entry := range within.entries {
		claims.owned = append(claims.owned, MergedKey{Path: append(slices.Clone(path), entry...)})
	}
}

func (s *Session) mergeNestedJSONKey(path string, doc *OrderedJSON, k string, incoming map[string]any, claims *jsonMergeClaims) error {
	// A value an earlier sync wrote whole now merges child by
	// child, so the claims move to the children. The old value
	// goes first while nobody has edited it, as it would if no
	// spec wrote the key any more; an edited one stays.
	if prior, ok := priorClaim(s.prior().MergedKeys(path), []string{k}); ok && prior.Items == nil {
		claims.released = append(claims.released, []string{k})
		if raw, found := doc.Get(k); found && unchangedSince(s.prior().MergedKeys(path), []string{k}, raw) {
			doc.Delete(k)
		}
	}
	children := make(map[string]any, len(incoming))
	priorKeys := s.prior().MergedKeys(path)
	_, wholeClaim := priorClaim(priorKeys, []string{k})
	for child, raw := range incoming {
		if inner, ok := raw.(nestedJSONObject); ok {
			object := NewOrderedJSON()
			if existing, found := jsonValueAt(doc, []string{k, child}); found && json.Unmarshal(existing, object) != nil {
				// A value the user wrote that is not an object stays.
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(inner.values)) {
				value, kind, items, follows := mergeClaim(inner.values[name])
				if _, remove := value.(removeJSONKey); remove {
					object.Delete(name)
					claims.released = append(claims.released, []string{k, child, name})
					continue
				}
				if err := object.Set(name, value); err != nil {
					return fmt.Errorf("marshal %s key %s.%s.%s: %w", path, k, child, name, err)
				}
				claims.record([]string{k, child, name}, kind, items, follows)
			}
			children[child] = object
			if object.Len() == 0 {
				children[child] = RemoveJSONKey
			}
			continue
		}
		childValue, childKind, childItems, childFollows := mergeClaim(raw)
		children[child] = childValue
		if childKind == claimWhole && !wholeClaim {
			if _, synced := priorClaim(priorKeys, []string{k, child}); !synced && s.replacesHandValue(doc, k, child, childValue) {
				claims.replacedHandValue = true
			}
		}
		if _, remove := childValue.(removeJSONKey); remove {
			claims.released = append(claims.released, []string{k, child})
			continue
		}
		claims.record([]string{k, child}, childKind, childItems, childFollows)
		claims.recordWithin([]string{k, child}, raw)
	}
	value := mergeJSONObject(doc, k, children)
	// An object sync emptied goes, so the file keeps no empty shell.
	if object, ok := value.(*OrderedJSON); ok && object.Len() == 0 && claimedUnder(priorKeys, k) {
		doc.Delete(k)
		claims.released = append(claims.released, []string{k})
		return nil
	}
	if err := doc.Set(k, value); err != nil {
		return fmt.Errorf("marshal %s key %s: %w", path, k, err)
	}
	return nil
}

func (s *Session) dropStaleJSONClaims(path string, doc *OrderedJSON, keys map[string]any, nested map[string]bool) [][]string {
	return s.dropStaleClaims(path, doc, func(keyPath []string) bool {
		value, set := keys[keyPath[0]]
		if !set {
			return false
		}
		unwrapped, _, _, _ := mergeClaim(value)
		if children, ok := unwrapped.(orderedChildren); ok {
			if len(keyPath) == 1 {
				return true
			}
			_, child := children.values[keyPath[1]]
			return child
		}
		incoming, isObject := unwrapped.(map[string]any)
		if !nested[keyPath[0]] || !isObject || len(keyPath) == 1 {
			return true
		}
		childValue, child := incoming[keyPath[1]]
		if inner, ok := childValue.(nestedJSONObject); ok && len(keyPath) > 2 {
			_, set := inner.values[keyPath[2]]
			return set
		}
		return child
	}, nil)
}

// claimedUnder reports whether the last sync claimed key or a value
// below it.
func claimedUnder(prior []MergedKey, key string) bool {
	return slices.ContainsFunc(prior, func(claim MergedKey) bool {
		return len(claim.Path) > 0 && claim.Path[0] == key
	})
}

// replacesHandValue reports whether value, which a spec now sets at
// parent.child, differs from one already on disk.
func (s *Session) replacesHandValue(doc *OrderedJSON, parent, child string, value any) bool {
	// Capture keeps no backup, unless a plan asks what the real write keeps.
	if s.IsCapturing() && !planningSideWrites() {
		return false
	}
	raw, found := doc.Get(parent)
	if !found {
		return false
	}
	existing := NewOrderedJSON()
	if json.Unmarshal(raw, existing) != nil {
		return false
	}
	current, found := existing.Get(child)
	return found && !sameJSONValue(current, value)
}

// saveReplacedHandValue keeps the file as `<path>.bak` before a merge
// writes a spec's value over one the user wrote, and reports it as a
// hand edit sync overwrote. An earlier `<path>.bak` is never replaced;
// a warning says so instead.
func (s *Session) saveReplacedHandValue(path string, dryRun bool) error {
	if dryRun || s.IsCapturing() || s.skipUnmanaged(path) {
		if s.IsCapturing() {
			s.planValueBackup(path)
		}
		return nil
	}
	cur := &onDisk{path: path, files: s.ProjectFileAccess()}
	backup := path + ".bak"
	switch err := s.backUpEdit(cur, backup); {
	case errors.Is(err, fs.ErrExist):
		s.Notes().Warnf("%s: a spec now sets a value you wrote there and replaces it; %s.bak already exists, so the value is not saved\n", path, path)
		return nil
	case err != nil:
		return fmt.Errorf("backup %s: %w", path, err)
	}
	s.noteBackup(path)
	s.mu.Lock()
	s.overwrote = append(s.overwrote, path)
	if s.transacting {
		s.txLog = append(s.txLog, txEntry{path: backup})
	}
	s.mu.Unlock()
	return nil
}

func mergeJSONObject(doc *OrderedJSON, key string, value any) any {
	incoming, ok := value.(map[string]any)
	if !ok {
		return value
	}
	// The object keeps the file's key order, and a value it does not set
	// keeps its bytes: a tool such as OpenCode reads the last matching
	// rule, so order is meaning.
	existing := NewOrderedJSON()
	if raw, found := doc.Get(key); found && json.Unmarshal(raw, existing) != nil {
		existing = NewOrderedJSON()
	}
	children := slices.Sorted(maps.Keys(incoming))
	for _, child := range children {
		childValue := incoming[child]
		if _, remove := childValue.(removeJSONKey); remove {
			existing.Delete(child)
			continue
		}
		if err := existing.Set(child, childValue); err != nil {
			return value
		}
	}
	return existing
}

// readExistingJSON parses path as an OrderedJSON, accepting JSONC.
// Source key order is preserved on the round-trip via OrderedJSON.
// dryRun returns empty so `--dry-run` previews stay pure; capture mode
// still reads so drift detection and `doctor --fix` see the user's
// sibling keys (#465).
//
// A missing or empty file returns an empty document so callers can
// layer their managed keys unconditionally. A file that exists but
// cannot be read, or fails to parse, returns an error: the caller's next move is to write the file,
// and returning empty there means writing the managed keys over the
// top of content nobody could read. That silent replacement is what
// deleted user keys from every JSONC config (#725).
func (s *Session) readExistingJSON(path string, dryRun bool) (*OrderedJSON, error) {
	if dryRun {
		return NewOrderedJSON(), nil
	}
	data, err := os.ReadFile(path)
	if IsAbsent(err) || errors.Is(err, syscall.ENOTDIR) {
		return NewOrderedJSON(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w (agnostic-ai will not overwrite a file it cannot read; fix its permissions or move it aside)", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return NewOrderedJSON(), nil
	}
	stripped, hadComments := StripJSONC(data)
	doc := NewOrderedJSON()
	if err := json.Unmarshal(stripped, doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w (agnostic-ai will not overwrite a file it cannot read; fix it or move it aside)", path, err)
	}
	doc.leadingBOM = bytes.HasPrefix(data, []byte("\xef\xbb\xbf"))
	if hadComments && !s.IsCapturing() {
		s.Notes().warnDroppedComments(path)
	}
	return doc, nil
}

func (n *Notes) warnDroppedComments(path string) {
	n.Warnf("%s: comments are not preserved across a sync; every key is kept, the comments are dropped\n", path)
}

// ProvenanceMarker is the substring agnostic-ai writes into every
// generated document's header (e.g. `Generated by agnostic-ai`).
// Adapters use it to distinguish a previously generated file from a
// user-authored one before performing migration renames. Aliased to
// header.Marker so both packages share one source of truth.
const ProvenanceMarker = header.Marker

// MigrateLegacyFile renames a previously generated legacy file aside
// so the user notices the rename to a new default file name. Used by
// adapters whose default output filename changed across releases
// (`amp`: AGENT.md -> AGENTS.md, `warp`: WARP.md -> AGENTS.md).
//
// Behavior:
//   - Skipped when dryRun is true.
//   - Skipped while capture mode is active so `sync --check` and
//     `revert` do not mutate the working tree.
//   - Skipped when the legacy file is missing or does not carry the
//     agnostic-ai provenance marker (it is treated as user-authored
//     and left untouched).
//   - Skipped when the legacy path is user-owned (sync.unmanaged).
//   - Looks for the legacy file alongside the configured output
//     directory derived from cfg.Outputs[target].File (or the default
//     output path), so a custom output location migrates correctly.
//
// Errors are swallowed (logged nowhere) to keep this call site's
// existing void contract for amp and warp; a target that needs the
// error propagated, or whose legacy and new paths sit in different
// directories, should call MigrateLegacyPath directly instead.
func (s *Session) MigrateLegacyFile(cfg *config.Config, target, legacyName, defaultNewPath string, dryRun bool) {
	legacyPath := legacyFilePath(cfg, target, legacyName, defaultNewPath)
	_ = s.MigrateLegacyPath(target, legacyPath, defaultNewPath, dryRun)
}

// MigrateLegacyPath is MigrateLegacyFile for a legacy path that is
// already fully resolved, rather than a bare filename joined against
// the new default's own directory. Use it when the legacy and current
// paths sit in different directories, which legacyFilePath's
// same-directory join cannot express (antigravity's
// `.agent/AGENTS.md` -> `.agents/AGENTS.md`, #1114).
//
// Both halves of the move go through session-owned writes, not a bare
// os.Rename, so a StartTransaction / Rollback pair spanning the rest of
// the sync pass undoes it cleanly: the backup is a brand-new file
// (removed on rollback) and the legacy file's removal is
// transaction-logged with its prior bytes (restored on rollback). A
// caller with no open transaction sees the same net effect
// MigrateLegacyFile always had.
//
// The backup itself claims its name through createUntrackedFileExclusive,
// not WriteFile: it carries the legacy file's own provenance marker (it
// is a byte copy), so recording it into the sync ledger the way an
// ordinary generated output is recorded left it looking, to the next
// sync, like output this run stopped writing. Antigravity's own
// migration no longer touches `.agent/AGENTS.md` on that next run (it
// is already gone), so the ledger never re-records the backup, and the
// orphan sweep deleted a user's preserved bytes as if they were a stale
// generated file (#1114 review). The pre-Session `os.Rename` version of
// this migration (amp, warp) never had that failure mode, since a bare
// rename touches no bookkeeping at all; createUntrackedFileExclusive
// restores that guarantee while keeping the write transaction-aware.
//
// Skipped, like MigrateLegacyFile, on dryRun, during capture mode, when
// the legacy file is missing or carries no provenance marker, and when
// sync.unmanaged matches the legacy path. An existing `<legacyPath>.bak`
// is never overwritten, and the legacy file is never simply left in
// place either: leaving it in place once an earlier draft of this fix
// ran out of names to try was itself a data-loss bug (a file present
// in an older, already-persisted sync ledger but absent from this run's
// output set reads as an orphan to the next run's sweep, which deletes
// it on the strength of its own provenance marker, discarding whatever
// bytes it held that were not yet in any backup, #1114 review).
// MigrateLegacyPath instead numbers past a taken name (`.bak`, `.bak.1`,
// `.bak.2`, ...) until it finds one it can atomically claim; exhausting
// the search bound (1000 names, or every remaining candidate being
// sync.unmanaged) now returns an error instead of silently leaving the
// legacy file exposed to the next sweep, so the whole sync pass aborts
// before the sweep ever runs and the legacy file survives untouched
// (#1114 review).
// A real I/O failure on the backup write or the legacy removal is
// returned, not swallowed, so a caller wired into a transaction can
// roll the whole sync pass back instead of leaving a half-moved file.
func (s *Session) MigrateLegacyPath(target, legacyPath, defaultNewPath string, dryRun bool) error {
	if dryRun || s.IsCapturing() {
		if s.IsCapturing() {
			s.planLegacyMove(target, legacyPath)
		}
		return nil
	}
	data, err := os.ReadFile(legacyPath)
	if err != nil || !bytes.Contains(data, []byte(ProvenanceMarker)) || s.skipUnmanaged(legacyPath) {
		return nil
	}
	backupPath, err := s.claimUntrackedBackupPath(legacyPath, string(data), dryRun)
	if err != nil {
		return err
	}
	if backupPath == "" {
		return fmt.Errorf("%s: could not find a free backup name for %s after %d attempts; refusing to leave it exposed to the next orphan sweep",
			target, legacyPath, maxUntrackedBackupAttempts)
	}
	if _, err := s.RemoveOwned(legacyPath, "", dryRun); err != nil {
		return fmt.Errorf("remove %s: %w", legacyPath, err)
	}
	newName := filepath.Base(defaultNewPath)
	s.Notes().Warnf("%s: renamed legacy %s to %s; new layout writes %s\n",
		target, legacyPath, filepath.Base(backupPath), newName)
	return nil
}

// maxUntrackedBackupAttempts bounds the numbered-suffix search in
// claimUntrackedBackupPath so a pathological pile of prior `.bak.N`
// files (or an unmanaged pattern matching all of them) cannot loop
// forever.
const maxUntrackedBackupAttempts = 1000

// claimUntrackedBackupPath atomically claims and writes the first of
// `<legacyPath>.bak`, `<legacyPath>.bak.1`, `<legacyPath>.bak.2`, ...
// that is neither sync.unmanaged nor already occupied, so
// MigrateLegacyPath can always park a legacy file's current bytes
// somewhere instead of discarding them when an earlier backup already
// claims the conventional name. "" (with a nil error) means every
// candidate within the search bound was unmanaged or taken.
//
// Each candidate goes through createUntrackedFileExclusive rather than
// a separate os.Stat existence check followed by a write: that
// check-then-write pair both raced a concurrent writer for the same
// name and, worse, treated a dangling symlink at a candidate path as
// "free" (os.Stat follows the link and reports the link itself
// missing), so the write that followed created a file at wherever the
// symlink actually pointed, possibly outside the project (#1114
// review). O_EXCL folds the existence check and the claim into one
// atomic operation and never follows a symlink at the final path
// component, so both the race and the escape are closed at the same
// time, and no separate Lstat pre-check is needed to get there.
func (s *Session) claimUntrackedBackupPath(legacyPath, content string, dryRun bool) (string, error) {
	for i := range maxUntrackedBackupAttempts {
		candidate := legacyPath + ".bak"
		if i > 0 {
			candidate = fmt.Sprintf("%s.%d", candidate, i)
		}
		if s.IsUnmanaged(candidate) {
			continue
		}
		ok, err := s.createUntrackedFileExclusive(candidate, content, dryRun)
		if err != nil {
			return "", fmt.Errorf("backup %s: %w", legacyPath, err)
		}
		if ok {
			return candidate, nil
		}
	}
	return "", nil
}

// legacyFilePath resolves legacyName against the directory holding the
// target's current entry-point output, honoring an outputs.<target>.file
// override the same way MigrateLegacyFile's rename target does.
func legacyFilePath(cfg *config.Config, target, legacyName, defaultNewPath string) string {
	rootDir := filepath.Dir(OutputFile(cfg, target, defaultNewPath))
	if rootDir == "." || rootDir == "" {
		return legacyName
	}
	return filepath.Join(rootDir, legacyName)
}

// WarnIfLegacyFileOutranksEntryPoint fires when legacyName exists next to
// the resolved entry-point file without the agnostic-ai provenance marker.
// MigrateLegacyFile already leaves such a file untouched, since it reads
// as real user content, but for a vendor whose CLI reads the legacy
// filename ahead of the new default that silence hides a total delivery
// failure rather than a harmless leftover: every rule sync just wrote to
// defaultNewPath never reaches the tool.
//
// Warp is the motivating case: "If both WARP.md and AGENTS.md exist in
// the same directory, WARP.md takes priority"
// (docs.warp.dev/agents/capabilities/rules, target-audit 2026-09-08,
// #691). Callers opt in per target; amp's AGENT.md is a documented
// fallback read only when AGENTS.md is absent, so it never calls this.
//
// Skipped while capture mode is active: `sync` itself runs every
// adapter once in capture mode first (collision detection) and once for
// real, and only the real pass should print. `sync --check` / `status`
// / `revert` never leave capture mode, so this stays silent there too,
// the same tradeoff MigrateLegacyFile's own rename already makes.
func (s *Session) WarnIfLegacyFileOutranksEntryPoint(cfg *config.Config, target, legacyName, defaultNewPath string) {
	if s.IsCapturing() {
		return
	}
	legacyPath := legacyFilePath(cfg, target, legacyName, defaultNewPath)
	data, err := os.ReadFile(legacyPath)
	if err != nil || bytes.Contains(data, []byte(ProvenanceMarker)) {
		return
	}
	newName := filepath.Base(defaultNewPath)
	s.Notes().Warnf("%s: %s takes priority over %s; it is not agnostic-ai-generated, so none of the synced rules reach %s until you rename or remove it\n",
		target, legacyPath, newName, target)
}

// MergeJSONFileOrdered is MergeJSONFileNested with the keys a new file
// gets written in order, such as a version key before the data.
func (s *Session) MergeJSONFileOrdered(path string, keys map[string]any, nestedKeys, order []string, dryRun bool) error {
	nested := make(map[string]bool, len(nestedKeys))
	for _, key := range nestedKeys {
		nested[key] = true
	}
	return s.mergeJSONFile(path, keys, nested, order, dryRun)
}
