package claude

import (
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// reservedMCPNames are the built-in servers code.claude.com/docs/en/mcp
// lists under "Reserved names": "If your configuration defines a server
// with a reserved name, Claude Code skips it at load time".
var reservedMCPNames = []string{"workspace", "claude-in-chrome", "computer-use", "Claude Preview", "Claude Browser"}

// reservedSkillNames returns the skill or command names Claude Code
// would see for e: the folder or file name, and a frontmatter `name`
// set under x-claude. Claude Code checks both.
func reservedSkillNames(e spec.Entry) []string {
	names := []string{e.Name}
	if custom, _ := emit.CustomTargetMeta(e.Meta, target); custom != nil {
		if name, _ := custom["name"].(string); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// noteReservedNames reports specs written under a name Claude Code
// reserves. The files are still written: the name may be right for
// another tool that reads them, and Claude Code prints its own notice.
// `computer-use` is reserved only on a Mac with computer use on
// (2.1.332), so it gets its own conditional note; the `anthropic-skills`
// namespace is reserved everywhere.
func noteReservedNames(skills, commands, mcps []spec.Entry) {
	var namespace, computerUse int
	for _, e := range append(append([]spec.Entry(nil), skills...), commands...) {
		names := reservedSkillNames(e)
		switch {
		case slices.ContainsFunc(names, func(n string) bool {
			return n == "anthropic-skills" || strings.HasPrefix(n, "anthropic-skills:")
		}):
			namespace++
		case slices.Contains(names, "computer-use"):
			computerUse++
		}
	}
	if namespace > 0 {
		emit.NoteProject("claude: " + strconv.Itoa(namespace) + " skill(s) or command(s) use the name anthropic-skills, which Claude Code reserves and does not load; rename them")
	}
	if computerUse > 0 {
		emit.NoteProject("claude: " + strconv.Itoa(computerUse) + " skill(s) or command(s) are named computer-use, which Claude Code does not load on a Mac with computer use on; rename them if the project is used there")
	}
	var servers int
	for _, e := range mcps {
		if slices.Contains(reservedMCPNames, e.Name) {
			servers++
		}
	}
	emit.NoteFieldNoOp(target, spec.KindMCP, "name", servers,
		"Claude Code reserves the names of its built-in servers ("+strings.Join(reservedMCPNames, ", ")+") and skips a server that uses one; rename it")
}
