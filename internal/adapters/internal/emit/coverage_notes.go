package emit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Coverage notes surface "opt-in gaps": a spec kind an adapter declares
// support for (so no "unsupported" warning fires) but does not emit by
// default. The content only materializes behind an `outputs.<target>.*`
// key, or stays source-dir only. Without a note these kinds are silently
// skipped and the user has no signal that content did not reach a target.
//
// The store mirrors the capability-warning buffer: adapters call
// NoteCoverageGap at their skip site, sync flushes once via
// FlushCoverageNotes, and a digest feeds the same sticky-suppression as
// the capability warnings so unchanged notes do not repeat across runs.

type pendingNote struct {
	target string
	kind   spec.Kind
	count  int
	// via is the user-facing hint: the config key to set so the content
	// reaches the target, or a phrase like "source-dir only" when there
	// is no key.
	via string
}

// pendingFieldNote is a coverage note for one attribute on a spec whose
// target has no home for it: the entry itself still emits in full, only
// this field goes in inert (the target's file format has no key for it,
// or a same-named key means something unrelated there). Kept as a
// distinct case from pendingNote, whose subject never reaches the target
// at all, so the rendered sentence never implies the entry itself is
// missing when only one of its fields is.
type pendingFieldNote struct {
	target string
	kind   spec.Kind
	field  string
	count  int
	// reason is a short, user-facing phrase explaining why the field has
	// no effect, e.g. "no file-based way to pre-disable a project-scoped
	// MCP server".
	reason     string
	suggestion string
}

// pendingSurfaceNote is a coverage note for a spec that emits in full
// and then lands differently across the target's own execution
// surfaces: the file is written, one surface honors it, another
// ignores it. Kept apart from pendingFieldNote, whose subject is inert
// everywhere on the target, so a note about one surface never reads as
// the whole target dropping the spec.
type pendingSurfaceNote struct {
	target string
	kind   spec.Kind
	count  int
	// surface is the vendor's own name for the surface that ignores the
	// spec, e.g. "Copilot cloud agent".
	surface string
	// reason is a short, user-facing phrase explaining the split and how
	// to land on the other side of it.
	reason string
}

type coverageBuffer struct {
	mu             sync.Mutex
	pending        []pendingNote
	pendingField   []pendingFieldNote
	pendingSurface []pendingSurfaceNote
	// pendingText holds notes about the project as a whole rather than
	// one target's emission, e.g. two targets' outputs overlapping in a
	// tree a third vendor reads. Already a full sentence; no grouping.
	pendingText []string
	// textOwners names the target, kind and count of a text note that
	// is about one target's specs, keyed by its text. Text notes with no
	// entry belong to the project.
	textOwners map[string]DropRecord
	// environmentFields holds, per target, the environment fields its
	// specs set, so a field one target ignores and another reads is not
	// reported as having no effect.
	environmentFields map[string]map[string]bool
	// omitted holds the specs a target's output left out whole, which
	// outlive a flush so the list of what each tool reads skips them.
	omitted map[omittedEntry]bool
}

type omittedEntry struct {
	target string
	kind   spec.Kind
	name   string
}

// NoteEntryOmitted records that target's output leaves out the spec of
// kind named name, so the list of what target reads does not name it.
// Call it next to the coverage note that says why.
func (collector *Notes) EntryOmitted(target string, kind spec.Kind, name string) {
	if !collector.Records() {
		return
	}
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	if coverage.omitted == nil {
		coverage.omitted = map[omittedEntry]bool{}
	}
	coverage.omitted[omittedEntry{target, kind, name}] = true
	coverage.mu.Unlock()
}

func NoteEntryOmitted(target string, kind spec.Kind, name string) {
	(*Notes)(nil).EntryOmitted(target, kind, name)
}

// OmittedEntry reports whether target's output left out the spec of
// kind named name since the last ResetCoverageNotes.
func (collector *Notes) OmittedEntry(target string, kind spec.Kind, name string) bool {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	return coverage.omitted[omittedEntry{target, kind, name}]
}

func OmittedEntry(target string, kind spec.Kind, name string) bool {
	return (*Notes)(nil).OmittedEntry(target, kind, name)
}

// RecordEnvironmentFields records the fields that target's environment
// specs set: each top-level field with a value, and each dev-commands
// entry field as `dev-commands.<field>`. A no-effect note on one target
// is dropped when another target got the field and noted nothing about
// it, since one shared spec feeds every tool its own part.
func (collector *Notes) RecordEnvironmentFields(target string, envs []spec.Entry) {
	if !collector.Records() {
		return
	}
	coverage := &collector.buffer().coverage
	if len(envs) == 0 {
		return
	}
	fields := map[string]bool{}
	for _, e := range envs {
		meta := collector.ResolveMeta(e.Meta, target)
		for k, v := range meta {
			if hasValue(v) {
				fields[k] = true
			}
		}
		cmds, _ := meta["dev-commands"].([]any)
		for _, c := range cmds {
			m, _ := c.(map[string]any)
			for k, v := range m {
				if hasValue(v) {
					fields["dev-commands."+k] = true
				}
			}
		}
	}
	coverage.mu.Lock()
	if coverage.environmentFields == nil {
		coverage.environmentFields = map[string]map[string]bool{}
	}
	coverage.environmentFields[target] = fields
	coverage.mu.Unlock()
}

func RecordEnvironmentFields(target string, envs []spec.Entry) {
	(*Notes)(nil).RecordEnvironmentFields(target, envs)
}

// pruneFieldNotesLocked drops each environment field note whose field
// another target got and noted nothing about, so the digest, the count,
// and the flush all see the notes that print. Caller holds
// coverageNoteState.mu.
func (coverage *coverageBuffer) pruneFieldNotesLocked() {
	if len(coverage.environmentFields) == 0 {
		return
	}
	noted := map[string]bool{}
	for _, p := range coverage.pendingField {
		if p.kind == spec.KindEnvironment {
			noted[p.target+"\x00"+p.field] = true
		}
	}
	// A note on `dev-commands` as a whole covers each of its fields.
	notedBy := func(t, field string) bool {
		parent, _, _ := strings.Cut(field, ".")
		return noted[t+"\x00"+field] || noted[t+"\x00"+parent]
	}
	readElsewhere := func(p pendingFieldNote) bool {
		for t, fields := range coverage.environmentFields {
			if t != p.target && fields[p.field] && !notedBy(t, p.field) {
				return true
			}
		}
		return false
	}
	kept := coverage.pendingField[:0]
	for _, p := range coverage.pendingField {
		if p.kind != spec.KindEnvironment || !readElsewhere(p) {
			kept = append(kept, p)
		}
	}
	coverage.pendingField = kept
}

// NoteCoverageGap records that count specs of kind reach target only via
// the hint `via` (a config key such as
// `outputs.gemini.emit-skills-as-commands`, or a phrase like
// "source-dir only"). No-op when count is zero so a note never fires for
// an absent kind. Notes buffer until FlushCoverageNotes renders them.
func (collector *Notes) CoverageGap(target string, kind spec.Kind, count int, via string) {
	coverage := &collector.buffer().coverage
	if count <= 0 || collector.skipsCoverage() {
		return
	}
	coverage.mu.Lock()
	coverage.pending = append(coverage.pending, pendingNote{
		target: target, kind: kind, count: count, via: via,
	})
	coverage.mu.Unlock()
}

func NoteCoverageGap(target string, kind spec.Kind, count int, via string) {
	(*Notes)(nil).CoverageGap(target, kind, count, via)
}

// NoteFieldNoOp records that count specs of kind reach target in full,
// but field has no effect once they land there: the target's config
// format has no key for it, or a same-named key means something
// unrelated. Use this instead of NoteCoverageGap when the entry itself is
// not downgraded and only one of its attributes is silently inert — the
// two render as different sentences so neither implies the other's
// failure mode. reason is a short, user-facing phrase, e.g. "no
// file-based way to pre-disable a project-scoped MCP server". No-op when
// count is zero. Notes buffer until FlushCoverageNotes renders them.
func (collector *Notes) FieldNoOp(target string, kind spec.Kind, field string, count int, reason string) {
	collector.noteFieldNoOp(target, kind, field, count, reason, false)
}

func NoteFieldNoOp(target string, kind spec.Kind, field string, count int, reason string) {
	(*Notes)(nil).FieldNoOp(target, kind, field, count, reason)
}

// NoteSkillFieldNoOp is NoteFieldNoOp for a skill; shared marks a copy
// in a shared user-level skills directory, which carries no target overrides.
func (collector *Notes) NoteSkillFieldNoOp(target, field string, count int, reason string, shared bool) {
	collector.noteFieldNoOp(target, spec.KindSkill, field, count, reason, shared)
}

func NoteSkillFieldNoOp(target, field string, count int, reason string, shared bool) {
	(*Notes)(nil).NoteSkillFieldNoOp(target, field, count, reason, shared)
}

func (collector *Notes) noteFieldNoOp(target string, kind spec.Kind, field string, count int, reason string, shared bool) {
	coverage := &collector.buffer().coverage
	if kind == spec.KindEnvironment && (field == spec.EnvironmentVariablesField || field == spec.EnvironmentAllowedDomainsField) {
		return
	}
	if count <= 0 || collector.skipsCoverage() {
		return
	}
	// Built before locking: the first call renders every adapter, and a
	// renderer that records a note would otherwise deadlock.
	suggestion := fieldNoteSuggestion(kind, field, reason, shared)
	coverage.mu.Lock()
	coverage.pendingField = append(coverage.pendingField, pendingFieldNote{
		target: target, kind: kind, field: field, count: count, reason: reason,
		suggestion: suggestion,
	})
	coverage.mu.Unlock()
}

// NoteSurfaceGap records that count specs of kind emit to target and
// then run on some of its surfaces but not surface. Use this instead of
// NoteFieldNoOp when the target does honor the spec somewhere: a
// field-no-op note claims the whole target ignores it, which would be
// false. reason is a short, user-facing phrase, e.g. "a cloud agent job
// honors bash and command entries only". No-op when count is zero.
// Notes buffer until FlushCoverageNotes renders them.
func (collector *Notes) SurfaceGap(target string, kind spec.Kind, count int, surface, reason string) {
	coverage := &collector.buffer().coverage
	if count <= 0 || collector.skipsCoverage() {
		return
	}
	coverage.mu.Lock()
	coverage.pendingSurface = append(coverage.pendingSurface, pendingSurfaceNote{
		target: target, kind: kind, count: count, surface: surface, reason: reason,
	})
	coverage.mu.Unlock()
}

func NoteSurfaceGap(target string, kind spec.Kind, count int, surface, reason string) {
	(*Notes)(nil).SurfaceGap(target, kind, count, surface, reason)
}

// NoteProject records a project-wide note that belongs to no single
// target, so none of the per-target shapes above fit. text is the full
// sentence after the `note: ` prefix. Buffering it here, instead of
// printing at the call site, gives it the same unchanged-since-last-sync
// suppression as every other note. No-op on empty text.
func (collector *Notes) Project(text string) {
	coverage := &collector.buffer().coverage
	if text == "" || collector.skipsCoverage() {
		return
	}
	coverage.mu.Lock()
	coverage.pendingText = append(coverage.pendingText, text)
	coverage.mu.Unlock()
}

func NoteProject(text string) {
	(*Notes)(nil).Project(text)
}

// NoteTargetText records a note about count specs of kind on target
// whose sentence fits none of the shapes above. text is the full
// sentence after the `note: ` prefix; it prints as a project note does,
// and its record names target, kind and count.
func (collector *Notes) NoteTargetText(target string, kind spec.Kind, count int, text string) {
	coverage := &collector.buffer().coverage
	if text == "" || collector.skipsCoverage() {
		return
	}
	coverage.mu.Lock()
	if coverage.textOwners == nil {
		coverage.textOwners = map[string]DropRecord{}
	}
	coverage.textOwners[text] = DropRecord{Target: target, Kind: kind, Count: count, Message: text}
	coverage.pendingText = append(coverage.pendingText, text)
	coverage.mu.Unlock()
}

func NoteTargetText(target string, kind spec.Kind, count int, text string) {
	(*Notes)(nil).NoteTargetText(target, kind, count, text)
}

// textDropRecordLocked is the record of a text note: its owner when one was
// recorded, else the project. Caller holds coverageNoteState.mu.
func (coverage *coverageBuffer) textDropRecordLocked(text string) DropRecord {
	if r, ok := coverage.textOwners[text]; ok {
		return r
	}
	return DropRecord{Target: projectNoteTarget, Message: text}
}

// FlushCoverageNotes prints one line per buffered coverage gap (whole
// entries that reach a target only via a hint), one line per buffered
// field no-op (entries that reach a target in full, minus one inert
// attribute), and one line per buffered surface gap (entries that reach
// a target but not every surface it runs on), then clears all three
// buffers. Safe to call when empty.
func (collector *Notes) FlushCoverageNotes() {
	collector.FlushCoverageNotesTo(collector.warner())
}

func FlushCoverageNotes() {
	(*Notes)(nil).FlushCoverageNotes()
}

func (collector *Notes) FlushCoverageNotesTo(w io.Writer) {
	buffer := collector.buffer()
	buffer.coverage.mu.Lock()
	defer buffer.coverage.mu.Unlock()
	buffer.writeMu.Lock()
	defer buffer.writeMu.Unlock()
	buffer.coverage.flushGapNotesLocked(w)
	buffer.coverage.flushFieldNotesLocked(w)
	buffer.coverage.flushSurfaceNotesLocked(w)
	buffer.coverage.flushProjectNotesLocked(w)
}

// flushProjectNotesLocked prints each distinct project note once, in
// the order recorded. Caller holds coverageNoteState.mu.
func (coverage *coverageBuffer) flushProjectNotesLocked(w io.Writer) {
	seen := map[string]bool{}
	for _, text := range coverage.pendingText {
		if seen[text] {
			continue
		}
		seen[text] = true
		printNoteLine(w, "  note: %s", text)
	}
	coverage.pendingText = nil
}

// flushGapNotesLocked prints one line per (kind, count, via) group across
// all buffered targets. Targets that share the same (kind, count, via)
// join on one line. Caller holds coverageNoteState.mu.
func (coverage *coverageBuffer) flushGapNotesLocked(w io.Writer) {
	if len(coverage.pending) == 0 {
		return
	}
	type key struct {
		kind  spec.Kind
		count int
		via   string
	}
	order := []key{}
	groups := map[key][]string{}
	seen := map[string]bool{} // target+kind+via dedup within one flush
	for _, p := range coverage.pending {
		dedupKey := p.target + "\x00" + string(p.kind) + "\x00" + p.via
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		k := key{p.kind, p.count, p.via}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], p.target)
	}
	for _, k := range order {
		targets := groups[k]
		printNoteLine(w, "  note: %s", gapNoteText(k.kind, k.count, k.via, targets))
	}
	coverage.pending = nil
}

// flushFieldNotesLocked prints one line per (kind, field, count, reason)
// group across all buffered targets. Deliberately a different sentence
// shape from flushGapNotesLocked: "field has no effect on target", never
// "reaches target only ...", since the entry itself did reach the target.
// Caller holds coverageNoteState.mu.
func (coverage *coverageBuffer) flushFieldNotesLocked(w io.Writer) {
	coverage.pruneFieldNotesLocked()
	if len(coverage.pendingField) == 0 {
		coverage.environmentFields = nil
		return
	}
	// suggestion is part of the key: one note can need different fixes,
	// such as a shared user-level skill folder that has no target overrides.
	type key struct {
		kind       spec.Kind
		field      string
		count      int
		reason     string
		suggestion string
	}
	order := []key{}
	groups := map[key][]string{}
	seen := map[string]bool{} // target+kind+field+reason dedup within one flush
	for _, p := range coverage.pendingField {
		dedupKey := p.target + "\x00" + string(p.kind) + "\x00" + p.field + "\x00" + p.reason
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		k := key{p.kind, p.field, p.count, p.reason, p.suggestion}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], p.target)
	}
	for _, k := range order {
		targets := groups[k]
		printNoteLine(w, "  note: %s (%s)", fieldNoteText(k.kind, k.field, k.count, targets), k.reason)
		if k.suggestion != "" {
			printNoteLine(w, "    fix: %s", k.suggestion)
		}
	}
	coverage.pendingField = nil
	coverage.environmentFields = nil
}

// flushSurfaceNotesLocked prints one line per (kind, count, surface,
// reason) group across all buffered targets. A third sentence shape
// again: the entry reached the target, and every field on it is live,
// so neither of the other two sentences would be true. Caller holds
// coverageNoteState.mu.
func (coverage *coverageBuffer) flushSurfaceNotesLocked(w io.Writer) {
	if len(coverage.pendingSurface) == 0 {
		return
	}
	type key struct {
		kind    spec.Kind
		count   int
		surface string
		reason  string
	}
	order := []key{}
	groups := map[key][]string{}
	seen := map[string]bool{} // target+kind+surface+reason dedup within one flush
	for _, p := range coverage.pendingSurface {
		dedupKey := p.target + "\x00" + string(p.kind) + "\x00" + p.surface + "\x00" + p.reason
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		k := key{p.kind, p.count, p.surface, p.reason}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], p.target)
	}
	for _, k := range order {
		printNoteLine(w, "  note: %s (%s)", surfaceNoteText(k.kind, k.count, k.surface, groups[k]), k.reason)
	}
	coverage.pendingSurface = nil
}

// gapNoteText is the sentence for a coverage gap. A config-key hint
// reads as "only via outputs.x.y"; a free-text reason (no materialize
// key) reads as "only in the source dir (reason)".
func gapNoteText(kind spec.Kind, count int, via string, targets []string) string {
	tail := "via " + via
	if !strings.HasPrefix(via, "outputs.") {
		tail = "in the source dir (" + via + ")"
	}
	return fmt.Sprintf("%d %s %s %s only %s", count, pluralizeKind(kind, count), reachVerb(count), strings.Join(targets, ", "), tail)
}

// fieldNoteText is the sentence for a field no-op, before its reason.
func fieldNoteText(kind spec.Kind, field string, count int, targets []string) string {
	return fmt.Sprintf("`%s` on %d %s has no effect on %s", field, count, pluralizeKind(kind, count), strings.Join(targets, ", "))
}

// surfaceNoteText is the sentence for a surface gap, before its reason.
func surfaceNoteText(kind spec.Kind, count int, surface string, targets []string) string {
	return fmt.Sprintf("%d %s %s %s but not %s", count, pluralizeKind(kind, count), reachVerb(count), strings.Join(targets, ", "), surface)
}

// reachVerb agrees the verb with the subject count: "reaches" for a
// single spec, "reach" for many.
func reachVerb(n int) string {
	if n == 1 {
		return "reaches"
	}
	return "reach"
}

// ResetCoverageNotes clears buffered coverage gaps, field no-ops,
// surface gaps, project notes, and omitted entries without printing.
// Used by tests and by `sync --watch` between runs.
func (collector *Notes) ResetCoverageNotes() {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	coverage.discardCoverageNotesLocked()
	coverage.environmentFields = nil
	coverage.omitted = nil
	coverage.mu.Unlock()
}

func ResetCoverageNotes() {
	(*Notes)(nil).ResetCoverageNotes()
}

// DiscardCoverageNotes clears the buffered notes without printing, as a
// flush would, and keeps the omitted entries for the list of what each
// tool reads.
func (collector *Notes) DiscardCoverageNotes() {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	coverage.discardCoverageNotesLocked()
	coverage.mu.Unlock()
}

func DiscardCoverageNotes() {
	(*Notes)(nil).DiscardCoverageNotes()
}

func (coverage *coverageBuffer) discardCoverageNotesLocked() {
	coverage.pending = nil
	coverage.pendingField = nil
	coverage.pendingSurface = nil
	coverage.pendingText = nil
}

// CoverageNotesDigest returns a stable hex digest of the buffered
// coverage gaps, field no-ops, and surface gaps, suitable for comparing
// across sync runs to suppress unchanged repeats. Returns "" when
// nothing is pending.
func (collector *Notes) CoverageNotesDigest() string {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	coverage.pruneFieldNotesLocked()
	if len(coverage.pending) == 0 && len(coverage.pendingField) == 0 &&
		len(coverage.pendingSurface) == 0 && len(coverage.pendingText) == 0 {
		return ""
	}
	seen := map[string]bool{}
	keys := []string{}
	for _, p := range coverage.pending {
		k := fmt.Sprintf("gap\x00%s\x00%s\x00%d\x00%s", p.target, p.kind, p.count, p.via)
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	for _, p := range coverage.pendingField {
		k := fmt.Sprintf("field\x00%s\x00%s\x00%s\x00%d\x00%s", p.target, p.kind, p.field, p.count, p.reason)
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	for _, p := range coverage.pendingSurface {
		k := fmt.Sprintf("surface\x00%s\x00%s\x00%s\x00%d\x00%s", p.target, p.kind, p.surface, p.count, p.reason)
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	for _, text := range coverage.pendingText {
		k := "project\x00" + text
		if seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	slices.Sort(keys)
	sum := sha256.Sum256([]byte(strings.Join(keys, "\n")))
	return hex.EncodeToString(sum[:])
}

func CoverageNotesDigest() string {
	return (*Notes)(nil).CoverageNotesDigest()
}

// PendingCoverageNotesCount returns how many distinct coverage-gap
// (target, kind, via), field-no-op (target, kind, field, reason), and
// surface-gap (target, kind, surface, reason) notes are currently
// buffered. Used to size the suppression notice when
// sticky-suppressing unchanged repeats.
func (collector *Notes) PendingCoverageNotesCount() int {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	coverage.pruneFieldNotesLocked()
	seen := coverage.targetNoteKeysLocked()
	for _, text := range coverage.pendingText {
		seen["project\x00"+text] = true
	}
	return len(seen)
}

func PendingCoverageNotesCount() int {
	return (*Notes)(nil).PendingCoverageNotesCount()
}

// targetNoteKeysLocked returns one key per distinct coverage gap
// (target, kind, via), field no-op (target, kind, field, reason), and
// surface gap (target, kind, surface, reason). Caller holds
// coverageNoteState.mu.
func (coverage *coverageBuffer) targetNoteKeysLocked() map[string]bool {
	seen := map[string]bool{}
	for _, p := range coverage.pending {
		seen["gap\x00"+p.target+"\x00"+string(p.kind)+"\x00"+p.via] = true
	}
	for _, p := range coverage.pendingField {
		seen["field\x00"+p.target+"\x00"+string(p.kind)+"\x00"+p.field+"\x00"+p.reason] = true
	}
	for _, p := range coverage.pendingSurface {
		seen["surface\x00"+p.target+"\x00"+string(p.kind)+"\x00"+p.surface+"\x00"+p.reason] = true
	}
	return seen
}

// printNoteLine writes one note as one line of plain text. A note often
// carries a spec name, a field name or a path, which may hold a newline
// or a terminal control sequence; printed raw, that could forge a second
// line in sync output or a CI log. The line is escaped here, at the
// output, so every kind of note is covered and notes are still grouped
// and fingerprinted by their real text.
func printNoteLine(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintln(w, escapeNoteLine(fmt.Sprintf(format, args...)))
}

// lineBreaker reports a character that ends or rewrites a terminal line:
// a control character, one of the Unicode line and paragraph separators,
// or a bidi control, which unicode.IsControl leaves out.
func lineBreaker(r rune) bool {
	return unicode.IsControl(r) || r == '\U00002028' || r == '\U00002029' ||
		(r >= '\U0000202a' && r <= '\U0000202e') || (r >= '\U00002066' && r <= '\U00002069')
}

func escapeNoteLine(text string) string {
	if !strings.ContainsFunc(text, lineBreaker) {
		return text
	}
	var b strings.Builder
	for _, r := range text {
		if lineBreaker(r) {
			quoted := strconv.QuoteRuneToASCII(r)
			b.WriteString(quoted[1 : len(quoted)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
