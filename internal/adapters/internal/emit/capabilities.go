package emit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// Capabilities declares which spec kinds an adapter supports natively.
type Capabilities struct {
	// Target is the adapter name used in user-facing messages.
	Target string
	// Supports lists the spec kinds this adapter emits natively.
	Supports       []spec.Kind
	Scope          ScopeCapabilities
	ReferenceForms map[string]string
	// AgentFields lists the portable agent fields from
	// trackedAgentFields that this adapter writes, or drops under a
	// coverage note of its own. Every other tracked field an agent sets
	// is reported by ReportUnsupported, so no target drops one silently.
	AgentFields   []string
	SkillFields   SkillFieldCoverage
	CommandFields CommandFieldCoverage
	// AgentFieldReasons replaces the default reason of a dropped
	// tracked field when the target has a more specific one, such as
	// a native key that takes a different shape.
	AgentFieldReasons map[string]string
	// AgentFieldNativeKeys names, per tracked field, the native key under
	// `x-<target>` that a note recommends. Setting it counts as handling
	// the field, so the note stays quiet.
	AgentFieldNativeKeys map[string]string
	// SettingsFields lists the portable settings fields with a native
	// key on only some targets, today just "effort", that this adapter
	// writes. ReportUnsupported notes the field on every other target.
	SettingsFields []string
	// ForeignClaudeModels lists the ClaudeModelNames this target's agent
	// and settings `model` keys cannot load. ReportUnsupported notes each
	// agent, and the winning settings spec, whose shared `model` names one.
	ForeignClaudeModels []string
	// SettingsModelOverridden suppresses only the settings `model` note.
	SettingsModelOverridden bool
}

// ScopeCapabilities describes an adapter's native scoped instructions.
type ScopeCapabilities struct {
	// Document is the default instruction file relative to a scope directory.
	Document string
	// ReadsAgentsMD says the target also reads nested AGENTS.md files.
	ReadsAgentsMD bool
	// Filters says the adapter can project a scope into native file selectors.
	Filters bool
	// ListSelectors says native selectors can preserve literal commas as list items.
	ListSelectors bool
}

// ScopeCapabilitiesFor looks up scope declarations in the adapter registry.
// The adapters package installs its lookup during initialization.
var ScopeCapabilitiesFor = func(string) ScopeCapabilities { return ScopeCapabilities{} }

// trackedAgentFields maps each portable agent field with a native key on
// only some targets to the reason used when a target has none.
var trackedAgentFields = []struct{ field, reason string }{
	{"effort", "the agent file has no reasoning effort key"},
	{"mcpServers", "the agent file has no MCP server list"},
	{"maxTurns", "the agent file has no turn limit key"},
	{"background", "the agent file has no background run key"},
	{"hooks", "the agent file has no hook key"},
	{"permissionMode", "the agent file has no permission mode key"},
	{"disallowedTools", "sync does not write this portable deny list"},
}

// supports reports whether the adapter declares native support for k.
func (c Capabilities) supports(k spec.Kind) bool {
	return slices.Contains(c.Supports, k)
}

// Unsupported policies. Mirrors agnostic-ai.yaml `on-unsupported`.
const (
	OnUnsupportedWarn   = "warn"
	OnUnsupportedError  = "error"
	OnUnsupportedSilent = "silent"
)

// ReportUnsupported records unsupported (target, kind) pairs for later
// flushing, or returns an error immediately when mode is "error".
//
// Warnings are buffered so a sync over many adapters can group them by
// kind in a single line. Call FlushCapabilityWarnings at the end of a
// sync run to render the buffered output and clear state.
func ReportUnsupported(c Capabilities, b spec.Bundle, mode string, sessions ...*Session) error {
	var sess *Session
	if len(sessions) > 0 {
		sess = sessions[0]
	}
	notes := sess.Notes()
	for _, entry := range b.Settings {
		if _, present := entry.Meta["session-retention-days"]; present && entry.EmitsTo(c.Target) {
			notes.FieldNoOp(c.Target, spec.KindSettings, "session-retention-days", 1, "session retention is personal; only sync --scope user writes it")
		}
		if _, present := entry.Meta["voice"]; present && entry.EmitsTo(c.Target) {
			notes.FieldNoOp(c.Target, spec.KindSettings, "voice", 1, "voice is personal; only sync --scope user writes it")
		}
	}
	if mode == "" {
		mode = OnUnsupportedWarn
	}
	for _, k := range spec.AllKinds {
		if c.supports(k) || !b.Has(k) {
			continue
		}
		count := countKind(b, k)
		switch mode {
		case OnUnsupportedError:
			msg := fmt.Sprintf("  ! %s: %d %s skipped (target does not support %s)",
				c.Target, count, pluralizeKind(k, count), k)
			return errs.Coded(errs.CodeUnsupportedKind, "%s", msg)
		case OnUnsupportedSilent:
			continue
		default: // warn
			notes.recordUnsupported(c.Target, k, count)
		}
	}
	if c.supports(spec.KindHook) {
		if err := notes.ReportHookProjectRoot(c.Target, b.HooksFor(c.Target), mode, false); err != nil {
			return err
		}
	}
	if c.supports(spec.KindSettings) && !slices.Contains(c.SettingsFields, "effort") {
		notes.noteDroppedSettingsEffort(c.Target, b.Settings)
	}
	if c.supports(spec.KindSkill) {
		sess.ReportEntryNotes(b.Skills, func(skills []spec.Entry) {
			notes.NoteDroppedSkillFields(c.Target, skills, c.SkillFields)
		})
		if err := sess.reportEntryCoverage(b.Skills, mode, func(skills []spec.Entry) error {
			return notes.ReportClaudeBodySyntax(c.Target, spec.KindSkill, skills, mode)
		}); err != nil {
			return err
		}
	}
	if c.supports(spec.KindCommand) {
		sess.ReportEntryNotes(b.Commands, func(commands []spec.Entry) {
			notes.noteDroppedCommandFields(c, commands)
		})
		if err := sess.reportEntryCoverage(b.Commands, mode, func(commands []spec.Entry) error {
			return notes.ReportClaudeBodySyntax(c.Target, spec.KindCommand, commands, mode)
		}); err != nil {
			return err
		}
	}
	if c.supports(spec.KindAgent) {
		sess.ReportEntryNotes(b.Agents, func(agents []spec.Entry) {
			notes.NoteDroppedAgentFields(c, agents)
		})
	}
	return sess.reportEntryCoverage(b.Agents, mode, func(agents []spec.Entry) error {
		b.Agents = agents
		return notes.noteForeignClaudeModels(c, b, mode)
	})
}

// NoteDroppedAgentFields raises the notes for agent fields the target's
// agent file cannot hold, as project and user-level sync both write
// agents.
func (notes *Notes) NoteDroppedAgentFields(c Capabilities, agents []spec.Entry) {
	notes.noteDroppedAgentFields(c, agents)
	notes.NoteDroppedAgentReadonly(c.Target, agents)
}

func NoteDroppedAgentFields(c Capabilities, agents []spec.Entry) {
	(*Notes)(nil).NoteDroppedAgentFields(c, agents)
}

// noteDroppedAgentFields raises one field no-op note per tracked agent
// field the target neither writes nor reports itself. A field set only
// under `x-<target>` passes through with the rest of that block, so it is
// not dropped.
func (notes *Notes) noteDroppedAgentFields(c Capabilities, agents []spec.Entry) {
	for _, t := range trackedAgentFields {
		if slices.Contains(c.AgentFields, t.field) {
			continue
		}
		dropped := 0
		for _, a := range agents {
			custom, _ := a.Meta[XPrefix+c.Target].(map[string]any)
			if _, explicit := custom[t.field]; explicit {
				continue
			}
			if native, ok := c.AgentFieldNativeKeys[t.field]; ok {
				if _, set := custom[native]; set {
					continue
				}
			}
			v := notes.ResolveMeta(a.Meta, c.Target)[t.field]
			if t.field == "disallowedTools" && !hasToolName(v) {
				continue
			}
			if v != nil && v != "" && v != false {
				dropped++
			}
		}
		reason := t.reason
		if r, ok := c.AgentFieldReasons[t.field]; ok {
			reason = r
		}
		notes.FieldNoOp(c.Target, spec.KindAgent, t.field, dropped, reason)
	}
}

func noteDroppedAgentFields(c Capabilities, agents []spec.Entry) {
	(*Notes)(nil).noteDroppedAgentFields(c, agents)
}

func hasToolName(value any) bool {
	names := StringSlice(value)
	if text, ok := value.(string); ok {
		names = spec.SplitToolList(text)
	}
	return slices.ContainsFunc(names, func(name string) bool { return strings.TrimSpace(name) != "" })
}

func (notes *Notes) NoteDroppedAgentReadonly(target string, agents []spec.Entry) {
	if target == "claude" || target == "codex" || target == "cursor" || target == "factory" || target == "qwen" {
		return
	}
	dropped := 0
	for _, agent := range agents {
		if _, portable := agent.Meta["readonly"]; !portable {
			continue
		}
		if _, set := notes.ResolveMeta(agent.Meta, target)["readonly"].(bool); set {
			dropped++
		}
	}
	notes.FieldNoOp(target, spec.KindAgent, "readonly", dropped, "the agent file has no read-only mode")
}

func NoteDroppedAgentReadonly(target string, agents []spec.Entry) {
	(*Notes)(nil).NoteDroppedAgentReadonly(target, agents)
}

func (notes *Notes) noteDroppedSettingsEffort(target string, settings []spec.Entry) {
	dropped := 0
	for _, entry := range settings {
		if notes.SettingsEffort([]spec.Entry{entry}, target) != nil {
			dropped++
		}
	}
	notes.FieldNoOp(target, spec.KindSettings, "effort", dropped, "the settings file has no repository effort key")
}

type pendingWarn struct {
	target string
	kind   spec.Kind
	count  int
}

type warningBuffer struct {
	mu      sync.Mutex
	pending []pendingWarn
}

func (notes *Notes) recordUnsupported(target string, kind spec.Kind, count int) {
	if !notes.Records() {
		return
	}
	warnings := &notes.buffer().warnings
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	warnings.pending = append(warnings.pending, pendingWarn{target: target, kind: kind, count: count})
}

const capabilityWarningFix = "remove targets you do not use from `targets:` in agnostic-ai.yaml, or set `on-unsupported: silent` to hide these"

// FlushCapabilityWarnings prints one line per (kind, count) group across
// all buffered targets and clears the buffer. Safe to call when empty.
func (collector *Notes) FlushCapabilityWarnings() {
	warnings := &collector.buffer().warnings
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	if len(warnings.pending) == 0 {
		return
	}
	type key struct {
		k spec.Kind
		n int
	}
	order := []key{}
	groups := map[key][]string{}
	seen := map[string]bool{} // target+kind dedup within one flush
	for _, p := range warnings.pending {
		dedupKey := p.target + "\x00" + string(p.kind)
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		k := key{p.kind, p.count}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], p.target)
	}
	collector.buffer().writeMu.Lock()
	defer collector.buffer().writeMu.Unlock()
	w := collector.warner()
	bang := term.Bang(w)
	for _, k := range order {
		targets := groups[k]
		_, _ = fmt.Fprintf(w, "  %s %d %s unsupported by %s\n",
			bang, k.n, pluralizeKind(k.k, k.n), strings.Join(targets, ", "))
	}
	_, _ = fmt.Fprintln(w, "    fix: "+capabilityWarningFix)
	warnings.pending = nil
}

func FlushCapabilityWarnings() {
	(*Notes)(nil).FlushCapabilityWarnings()
}

// ResetCapabilityWarnings clears buffered warnings without printing.
// Used by tests and by `sync --watch` between runs.
func (collector *Notes) ResetCapabilityWarnings() {
	warnings := &collector.buffer().warnings
	warnings.mu.Lock()
	warnings.pending = nil
	warnings.mu.Unlock()
}

func ResetCapabilityWarnings() {
	(*Notes)(nil).ResetCapabilityWarnings()
}

// CapabilityWarningsDigest returns a stable hex digest of the currently
// buffered warnings, suitable for comparing across sync runs to suppress
// unchanged repeats. Returns "" when no warnings are pending.
func (collector *Notes) CapabilityWarningsDigest() string {
	warnings := &collector.buffer().warnings
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	if len(warnings.pending) == 0 {
		return ""
	}
	seen := map[string]bool{}
	keys := make([]string, 0, len(warnings.pending))
	for _, p := range warnings.pending {
		k := fmt.Sprintf("%s\x00%s\x00%d", p.target, p.kind, p.count)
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

func CapabilityWarningsDigest() string {
	return (*Notes)(nil).CapabilityWarningsDigest()
}

// PendingCapabilityWarningsCount returns how many distinct (target, kind)
// pairs are currently buffered. Used to decide whether to print a short
// suppression notice when sticky-suppressing repeats.
func (collector *Notes) PendingCapabilityWarningsCount() int {
	warnings := &collector.buffer().warnings
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	seen := map[string]bool{}
	for _, p := range warnings.pending {
		seen[p.target+"\x00"+string(p.kind)] = true
	}
	return len(seen)
}

func PendingCapabilityWarningsCount() int {
	return (*Notes)(nil).PendingCapabilityWarningsCount()
}

func countKind(b spec.Bundle, k spec.Kind) int {
	switch k {
	case spec.KindAgent:
		return len(b.Agents)
	case spec.KindSkill:
		return len(b.Skills)
	case spec.KindRule:
		return len(b.Rules)
	case spec.KindHook:
		return len(b.Hooks)
	case spec.KindMCP:
		return len(b.MCPs)
	case spec.KindCommand:
		return len(b.Commands)
	case spec.KindSettings:
		return len(b.Settings)
	case spec.KindReview:
		return len(b.Reviews)
	case spec.KindEnvironment:
		return len(b.Environments)
	case spec.KindIgnore:
		return len(b.Ignores)
	}
	return 0
}

func pluralizeKind(k spec.Kind, n int) string {
	return pluralizeWord(string(k), n)
}

// pluralizeWord appends an "s" for plural counts, but leaves a word that
// already ends in "s" (e.g. "settings") unchanged so it never doubles to
// "settingss".
func pluralizeWord(word string, n int) string {
	if n == 1 || strings.HasSuffix(word, "s") {
		return word
	}
	return word + "s"
}
