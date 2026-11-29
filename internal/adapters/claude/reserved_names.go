package claude

import (
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// reservedMCPNames are the built-in servers code.claude.com/docs/en/mcp
// lists under "Reserved names": "If your configuration defines a server
// with a reserved name, Claude Code skips it at load time".
var reservedMCPNames = []string{"workspace", "claude-in-chrome", "computer-use", "Claude Preview", "Claude Browser"}

// reservedSkillName reports a skill or command name Claude Code keeps
// for itself: `computer-use` (2.1.332, on a Mac with computer use on)
// and the `anthropic-skills` namespace.
func reservedSkillName(name string) bool {
	return name == "computer-use" || name == "anthropic-skills" || strings.HasPrefix(name, "anthropic-skills:")
}

// noteReservedNames reports specs written under a name Claude Code
// reserves. The files are still written: the name may be right for
// another tool that reads them, and Claude Code prints its own notice.
func noteReservedNames(skills, commands, mcps []spec.Entry) {
	count := func(entries []spec.Entry, reserved func(string) bool) int {
		var n int
		for _, e := range entries {
			if reserved(e.Name) {
				n++
			}
		}
		return n
	}
	const skillReason = "Claude Code reserves the names computer-use and anthropic-skills and does not load a skill or command that uses one; rename it"
	emit.NoteFieldNoOp(target, spec.KindSkill, "name", count(skills, reservedSkillName), skillReason)
	emit.NoteFieldNoOp(target, spec.KindCommand, "name", count(commands, reservedSkillName), skillReason)
	emit.NoteFieldNoOp(target, spec.KindMCP, "name",
		count(mcps, func(name string) bool { return slices.Contains(reservedMCPNames, name) }),
		"Claude Code reserves the names of its built-in servers ("+strings.Join(reservedMCPNames, ", ")+") and skips a server that uses one; rename it")
}
