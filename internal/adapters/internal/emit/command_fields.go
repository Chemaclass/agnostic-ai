package emit

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// commandFieldDroppers lists, per command field, the targets whose
// command file has no place for it. Sync writes the command there without
// the field. A parity test in internal/cli syncs one command to every
// target and fails when this table and the written files disagree.
var commandFieldDroppers = map[string][]string{
	"argument-hint": {"cursor", "gemini", "kilo", "kiro", "opencode", "qoder", "qwen", "trae"},
	"model":         {"factory", "gemini", "grok", "kiro", "pi", "qoder", "qwen", "trae"},
	"allowed-tools": {"augment", "cursor", "factory", "gemini", "kilo", "kiro", "opencode", "pi", "qoder", "qwen", "trae"},
}

// CommandFieldDroppers returns the targets that write a command without
// field, for the parity test.
func CommandFieldDroppers(field string) []string {
	return slices.Clone(commandFieldDroppers[field])
}

// TrackedCommandFields lists the command fields the notes cover.
func TrackedCommandFields() []string {
	return []string{"allowed-tools", "argument-hint", "model"}
}

// noteDroppedCommandFields raises one field no-op note per command field
// the target's command file cannot hold. A field set under `x-<target>`
// passes through with the rest of that block, so it is not counted.
func noteDroppedCommandFields(target string, commands []spec.Entry) {
	for _, field := range TrackedCommandFields() {
		if !slices.Contains(commandFieldDroppers[field], target) {
			continue
		}
		dropped := 0
		for _, c := range commands {
			custom, _ := c.Meta[XPrefix+target].(map[string]any)
			if _, explicit := custom[field]; explicit {
				continue
			}
			if v := ResolveMeta(c.Meta, target)[field]; v != nil && v != "" {
				dropped++
			}
		}
		NoteFieldNoOp(target, spec.KindCommand, field, dropped, "the command file has no such field")
	}
}
