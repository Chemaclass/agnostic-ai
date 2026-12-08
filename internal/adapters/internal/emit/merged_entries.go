package emit

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// entriesJSONValue is an object merge value merged entry by entry.
type entriesJSONValue struct {
	entries        map[string]any
	protectUnowned bool
}

// MergeJSONEntries, as an object value in a merge, merges its entries
// by name into the object already in the file instead of replacing the
// object. An entry the user added stays. One sync wrote before and no
// longer sets goes, unless the user edited it since. Sync claims only
// its own entries. Use it for a map whose entries are whole records,
// such as MCP servers (#1552).
func MergeJSONEntries(entries map[string]any) any {
	return entriesJSONValue{entries: entries}
}

// MergeJSONEntriesProtectingUnowned refuses to replace a different user-owned entry.
func MergeJSONEntriesProtectingUnowned(entries map[string]any) any {
	return entriesJSONValue{entries: entries, protectUnowned: true}
}

// MergeEntriesOf marks keys[key], when it is an object, to merge entry
// by entry (MergeJSONEntries). Call it after every other merge into
// keys, which expect plain values.
func MergeEntriesOf(keys map[string]any, key string) {
	if entries, ok := keys[key].(map[string]any); ok {
		keys[key] = MergeJSONEntries(entries)
	}
}

// PriorMergedKeys returns the values the last sync recorded for path in
// its ledger. The CLI sets it; nil means no record, as on a first sync.
var PriorMergedKeys func(path string) []MergedKey

// PriorMergedCreated reports whether sync created the merged file at
// path. The CLI sets it from the ledger.
var PriorMergedCreated func(path string) bool

// PriorMergedRecorded reports whether the last sync recorded the file at
// path as a merged write, even with no value of its own claimed in it.
// The CLI sets it from the ledger.
var PriorMergedRecorded func(path string) bool

func priorMergedKeys(path string) []MergedKey {
	if PriorMergedKeys == nil {
		return nil
	}
	return PriorMergedKeys(path)
}

// priorClaim returns the prior claim on keyPath.
func priorClaim(prior []MergedKey, keyPath []string) (MergedKey, bool) {
	i := slices.IndexFunc(prior, func(k MergedKey) bool { return slices.Equal(k.Path, keyPath) })
	if i < 0 {
		return MergedKey{}, false
	}
	return prior[i], true
}

// unchangedSince reports whether raw still holds the value the prior
// claim on keyPath recorded.
func unchangedSince(prior []MergedKey, keyPath []string, raw json.RawMessage) bool {
	claim, ok := priorClaim(prior, keyPath)
	return ok && claim.Items == nil && unchangedFrom(claim, raw)
}

// mergeJSONEntries returns the object at key in doc with entries merged
// in by name, and the paths of the entries sync now claims. An entry an
// earlier sync wrote, whole map or by name, that entries no longer
// holds goes while it is unchanged. A spec entry that replaces one the
// user wrote is noted. An entry JSON cannot encode, such as one holding a
// YAML .nan, fails the merge instead of being left out.
func (s *Session) mergeJSONEntries(path string, doc *OrderedJSON, key string, incoming entriesJSONValue) (*OrderedJSON, [][]string, error) {
	prior := priorMergedKeys(path)
	entries := incoming.entries
	merged := NewOrderedJSON()
	raw, found := doc.Get(key)
	if found {
		if err := json.Unmarshal(raw, merged); err != nil {
			if incoming.protectUnowned {
				return nil, nil, fmt.Errorf("parse %s key %s: %w", path, key, err)
			}
			merged = NewOrderedJSON()
		}
	}
	wholeOwned := found && unchangedSince(prior, []string{key}, raw)
	for _, name := range merged.Keys() {
		if _, wanted := entries[name]; wanted {
			continue
		}
		entryRaw, _ := merged.Get(name)
		if wholeOwned || unchangedSince(prior, []string{key, name}, entryRaw) {
			merged.Delete(name)
		}
	}
	names := slices.Sorted(maps.Keys(entries))
	claimed := make([][]string, 0, len(names))
	for _, name := range names {
		entryPath := []string{key, name}
		if entryRaw, had := merged.Get(name); had {
			if incoming.protectUnowned && !wholeOwned && !unchangedSince(prior, entryPath, entryRaw) && !sameJSONValue(entryRaw, entries[name]) {
				return nil, nil, fmt.Errorf("%s: refusing to replace user-owned %s entry %q; rename the spec or move the existing entry", path, key, name)
			}
			if !s.IsCapturing() {
				_, synced := priorClaim(prior, entryPath)
				_, wholeClaim := priorClaim(prior, []string{key})
				if !synced && !wholeClaim && !sameJSONValue(entryRaw, entries[name]) {
					s.Notes().Warnf("%s: the %q entry under %s comes from a spec now and replaces the one already there\n", path, name, key)
				}
			}
		}
		if err := merged.Set(name, entries[name]); err != nil {
			return nil, nil, fmt.Errorf("%s: %s entry %q has a value JSON cannot hold: %w", path, key, name, err)
		}
		claimed = append(claimed, entryPath)
	}
	return merged, claimed, nil
}

// MergeJSONEntriesInto merges object entries into an ordered document.
func (s *Session) MergeJSONEntriesInto(path string, doc *OrderedJSON, key string, entries map[string]any) (*OrderedJSON, error) {
	if raw, found := doc.Get(key); found {
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil || object == nil {
			if !s.IsCapturing() {
				s.Notes().Warnf("%s: %s from config replaces the value already there\n", path, key)
			}
		} else if !s.IsCapturing() {
			prior := priorMergedKeys(path)
			_, wholeClaim := priorClaim(prior, []string{key})
			for name, value := range entries {
				entryRaw, found := object[name]
				_, childClaim := priorClaim(prior, []string{key, name})
				if found && (wholeClaim || childClaim) && !unchangedSince(prior, []string{key}, raw) && !unchangedSince(prior, []string{key, name}, entryRaw) && !sameJSONValue(entryRaw, value) {
					s.Notes().Warnf("%s: the %q entry under %s replaces a user edit\n", path, name, key)
				}
			}
		}
	}
	merged, _, err := s.mergeJSONEntries(path, doc, key, entriesJSONValue{entries: entries})
	return merged, err
}

type orderSensitiveJSON struct{ value any }

func OrderSensitiveJSON(value any) any { return orderSensitiveJSON{value: value} }

func (v orderSensitiveJSON) MarshalJSON() ([]byte, error) { return MarshalJSONIndent(v.value) }

func sameJSONValue(raw json.RawMessage, value any) bool {
	encoded, err := json.Marshal(value)
	if err != nil || jsonValueSum(raw) != jsonValueSum(encoded) {
		return false
	}
	if _, sensitive := value.(orderSensitiveJSON); sensitive {
		return jsonOrderSum(raw) == jsonOrderSum(encoded)
	}
	return true
}

// DropRetiredMergedParents removes unchanged retired parents before current values merge into them.
func (s *Session) DropRetiredMergedParents(path string, doc *OrderedJSON, claimed []MergedKey, produced [][]string) [][]string {
	var released [][]string
	priorKeys := priorMergedKeys(path)
	for _, prior := range priorKeys {
		if len(prior.Path) == 0 || prior.Items != nil {
			continue
		}
		if slices.ContainsFunc(claimed, func(k MergedKey) bool { return isPathPrefix(k.Path, prior.Path) }) {
			continue
		}
		if !slices.ContainsFunc(produced, func(p []string) bool { return isPathPrefix(prior.Path, p) }) {
			continue
		}
		released = append(released, prior.Path)
		if raw, found := jsonValueAt(doc, prior.Path); found && unchangedSince(priorKeys, prior.Path, raw) {
			editJSONPath(doc, prior.Path, func(json.RawMessage) (any, bool, bool) { return nil, false, true })
		}
	}
	return released
}

// DropStaleMergedKeys releases retired claims while preserving produced values and user edits.
func (s *Session) DropStaleMergedKeys(path string, doc *OrderedJSON, claimed []MergedKey, released, produced [][]string) [][]string {
	settled := func(keyPath []string) bool {
		return slices.ContainsFunc(claimed, func(k MergedKey) bool { return slices.Equal(k.Path, keyPath) }) ||
			slices.ContainsFunc(released, func(p []string) bool { return isPathPrefix(p, keyPath) })
	}
	overlapsClaim := func(keyPath []string) bool {
		return slices.ContainsFunc(claimed, func(k MergedKey) bool {
			return isPathPrefix(keyPath, k.Path) || isPathPrefix(k.Path, keyPath)
		}) || slices.ContainsFunc(produced, func(p []string) bool {
			return isPathPrefix(keyPath, p) || isPathPrefix(p, keyPath)
		})
	}
	return s.dropStaleClaims(path, doc, settled, overlapsClaim)
}

// dropStaleClaims takes out each prior claim settled does not cover. A
// stale claim that overlaps one this write makes, an object holding a
// claimed value or a value inside a claimed object, only loses its
// claim: deleting it would take the current value with it.
func (s *Session) dropStaleClaims(path string, doc *OrderedJSON, settled, overlapsClaim func([]string) bool) [][]string {
	var dropped [][]string
	for _, claim := range priorMergedKeys(path) {
		if len(claim.Path) == 0 || settled(claim.Path) {
			continue
		}
		dropped = append(dropped, claim.Path)
		if overlapsClaim != nil && overlapsClaim(claim.Path) {
			continue
		}
		raw, found := jsonValueAt(doc, claim.Path)
		switch {
		case !found:
		case claim.Items != nil:
			editJSONPath(doc, claim.Path, func(raw json.RawMessage) (any, bool, bool) {
				return withoutItems(raw, claim.Items)
			})
		case unchangedFrom(claim, raw):
			editJSONPath(doc, claim.Path, func(json.RawMessage) (any, bool, bool) { return nil, false, true })
		case claim.Within != nil:
			editJSONPath(doc, claim.Path, func(raw json.RawMessage) (any, bool, bool) {
				return withoutItems(raw, claim.Within)
			})
		}
	}
	return dropped
}

func isPathPrefix(prefix, path []string) bool {
	return len(prefix) <= len(path) && slices.Equal(prefix, path[:len(prefix)])
}

// PriorClaimedItems returns the sums of the list entries the last sync
// claimed at keyPath in the merged file at path, one by one or within a
// list it claimed whole.
func PriorClaimedItems(path string, keyPath []string) []string {
	claim, _ := priorClaim(priorMergedKeys(path), keyPath)
	return append(slices.Clone(claim.Items), claim.Within...)
}

// StillClaimedItems returns the items the prior claim on keyPath in the
// file at path already holds, so a merge that claims only what it adds
// keeps them sync's.
func StillClaimedItems(path string, keyPath []string, items []string) []string {
	prior := PriorClaimedItems(path, keyPath)
	var kept []string
	for _, item := range items {
		if slices.Contains(prior, ContentSum(item)) {
			kept = append(kept, item)
		}
	}
	return kept
}
