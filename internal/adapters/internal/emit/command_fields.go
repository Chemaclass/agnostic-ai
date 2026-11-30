package emit

import (
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// commandFieldDroppers lists, per command field, the targets that omit
// the field from the generated command. A parity test in internal/cli syncs one command to every
// target and fails when this table and the written files disagree.
var commandFieldDroppers = map[string][]string{
	"argument-hint": {"cursor", "gemini", "kilo", "kiro", "opencode", "qoder", "qwen", "trae"},
	"model":         {"factory", "gemini", "grok", "kiro", "pi", "qoder", "qwen", "trae"},
	"allowed-tools": {"augment", "cursor", "factory", "gemini", "kilo", "kiro", "opencode", "pi", "qoder", "qwen", "trae"},
}

// commandOverrideFilterers write a fixed set of command fields, so one of
// the fields above set under `x-<target>` is dropped there too. Every
// other target passes its override block through.
var commandOverrideFilterers = []string{"cursor", "grok", "kiro", "pi"}

// CommandOverrideFilterers returns those targets, for the parity test.
func CommandOverrideFilterers() []string { return slices.Clone(commandOverrideFilterers) }

// CommandFieldDroppers returns the targets that write a command without
// field, for the parity test.
func CommandFieldDroppers(field string) []string {
	return slices.Clone(commandFieldDroppers[field])
}

// TrackedCommandFields lists the command fields the notes cover.
func TrackedCommandFields() []string {
	return []string{"allowed-tools", "argument-hint", "model"}
}

// noteDroppedCommandFields raises one note for each populated command field
// the adapter omits. A field set under `x-<target>`
// passes through with the rest of that block, so it is not counted,
// unless the target filters that block. A null override sets nothing.
func (notes *Notes) noteDroppedCommandFields(target string, commands []spec.Entry) {
	for _, field := range TrackedCommandFields() {
		if !slices.Contains(commandFieldDroppers[field], target) {
			continue
		}
		dropped := 0
		for _, c := range commands {
			custom, _ := c.Meta[XPrefix+target].(map[string]any)
			if _, explicit := custom[field]; explicit && !slices.Contains(commandOverrideFilterers, target) {
				continue
			}
			v := ResolveMeta(c.Meta, target)[field]
			if v == nil || (field == "allowed-tools" && !hasToolName(v)) {
				continue
			}
			if text, ok := v.(string); ok && strings.TrimSpace(text) == "" {
				continue
			}
			dropped++
		}
		notes.FieldNoOp(target, spec.KindCommand, field, dropped, "sync omits this field from the command file")
	}
}

func noteDroppedCommandFields(target string, commands []spec.Entry) {
	(*Notes)(nil).noteDroppedCommandFields(target, commands)
}
