package emit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// DropRecordFingerprint identifies the full user-visible diagnostic, including its fix.
func DropRecordFingerprint(record DropRecord) string {
	data, _ := json.Marshal(record)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SuppressKnownCapabilityWarnings removes known warnings and returns their distinct count.
func (collector *Notes) SuppressKnownCapabilityWarnings(known map[string]bool) int {
	warnings := &collector.buffer().warnings
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	removed := map[string]bool{}
	seen := map[string]bool{}
	kept := warnings.pending[:0]
	for _, p := range warnings.pending {
		identity := p.target + "\x00" + string(p.kind)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		r := warningDropRecord(p)
		key := DropRecordFingerprint(r)
		if known[key] {
			removed[key] = true
		} else {
			kept = append(kept, p)
		}
	}
	warnings.pending = kept
	return len(removed)
}

func SuppressKnownCapabilityWarnings(known map[string]bool) int {
	return (*Notes)(nil).SuppressKnownCapabilityWarnings(known)
}

// SuppressKnownCoverageNotes removes known notes while retaining omitted-entry tracking.
func (collector *Notes) SuppressKnownCoverageNotes(known map[string]bool) int {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	coverage.pruneFieldNotesLocked()
	// Pruning must use all target notes before selecting which ones to print.
	coverage.environmentFields = nil
	removed := map[string]bool{}
	isKnown := func(r DropRecord) bool {
		key := DropRecordFingerprint(r)
		if known[key] {
			removed[key] = true
			return true
		}
		return false
	}
	seen := map[string]bool{}
	gaps := coverage.pending[:0]
	for _, p := range coverage.pending {
		identity := "gap\x00" + p.target + "\x00" + string(p.kind) + "\x00" + p.via
		if seen[identity] {
			continue
		}
		seen[identity] = true
		r := gapDropRecord(p)
		if !isKnown(r) {
			gaps = append(gaps, p)
		}
	}
	coverage.pending = gaps
	fields := coverage.pendingField[:0]
	for _, p := range coverage.pendingField {
		identity := "field\x00" + p.target + "\x00" + string(p.kind) + "\x00" + p.field + "\x00" + p.reason
		if seen[identity] {
			continue
		}
		seen[identity] = true
		r := fieldDropRecord(p)
		if !isKnown(r) {
			fields = append(fields, p)
		}
	}
	coverage.pendingField = fields
	surfaces := coverage.pendingSurface[:0]
	for _, p := range coverage.pendingSurface {
		identity := "surface\x00" + p.target + "\x00" + string(p.kind) + "\x00" + p.surface + "\x00" + p.reason
		if seen[identity] {
			continue
		}
		seen[identity] = true
		r := surfaceDropRecord(p)
		if !isKnown(r) {
			surfaces = append(surfaces, p)
		}
	}
	coverage.pendingSurface = surfaces
	texts := coverage.pendingText[:0]
	for _, text := range coverage.pendingText {
		identity := "text\x00" + text
		if seen[identity] {
			continue
		}
		seen[identity] = true
		if !isKnown(coverage.textDropRecordLocked(text)) {
			texts = append(texts, text)
		}
	}
	coverage.pendingText = texts
	return len(removed)
}

func SuppressKnownCoverageNotes(known map[string]bool) int {
	return (*Notes)(nil).SuppressKnownCoverageNotes(known)
}
