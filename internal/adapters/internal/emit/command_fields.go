package emit

import (
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type CommandFieldCoverage struct {
	Dropped          []string
	FiltersOverrides bool
}

// noteDroppedCommandFields raises one note for each populated command field
// the adapter omits. A field set under `x-<target>`
// passes through with the rest of that block, so it is not counted,
// unless the target filters that block. A null override sets nothing.
func (notes *Notes) noteDroppedCommandFields(c Capabilities, commands []spec.Entry) {
	target := c.Target
	for _, field := range c.CommandFields.Dropped {
		dropped := 0
		for _, command := range commands {
			custom, _ := command.Meta[XPrefix+target].(map[string]any)
			if _, explicit := custom[field]; explicit && !c.CommandFields.FiltersOverrides {
				continue
			}
			v := ResolveMeta(command.Meta, target)[field]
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

// NoteDroppedCommandFields notes the command fields coverage drops for
// a caller outside project sync, such as user-level sync.
func (notes *Notes) NoteDroppedCommandFields(target string, coverage CommandFieldCoverage, commands []spec.Entry) {
	notes.noteDroppedCommandFields(Capabilities{Target: target, CommandFields: coverage}, commands)
}
