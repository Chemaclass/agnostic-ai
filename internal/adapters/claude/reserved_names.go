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
//
// Each note lists the specs by name. Sync hides a note whose text has not
// changed since the last run, so a count alone would hide a second spec
// that takes the place of a fixed one.
func noteReservedNames(skills, commands, mcps []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	var namespace, computerUse, servers []string
	for _, e := range append(append([]spec.Entry(nil), skills...), commands...) {
		names := reservedSkillNames(e)
		// Quoted: a spec name may hold a newline or a control character,
		// and the note must stay on one line.
		label := string(e.Kind) + " " + strconv.Quote(e.Name)
		switch {
		case slices.ContainsFunc(names, func(n string) bool {
			return n == "anthropic-skills" || strings.HasPrefix(n, "anthropic-skills:")
		}):
			namespace = append(namespace, label)
		case slices.Contains(names, "computer-use"):
			computerUse = append(computerUse, label)
		}
	}
	for _, e := range mcps {
		if slices.Contains(reservedMCPNames, e.Name) {
			servers = append(servers, strconv.Quote(e.Name))
		}
	}
	note := func(specs []string, text string) {
		if len(specs) > 0 {
			slices.Sort(specs)
			notes.Project("claude: " + text + ": " + strings.Join(specs, ", "))
		}
	}
	note(namespace, "Claude Code reserves the name anthropic-skills and does not load a skill or command that uses it; rename")
	note(computerUse, "Claude Code does not load a skill or command named computer-use on a Mac with computer use on; rename it if the project is used there")
	// A field note, so it still counts toward coverage.fail-on-notes and
	// matches a coverage.accept rule for the MCP `name` field.
	slices.Sort(servers)
	notes.FieldNoOp(target, spec.KindMCP, "name", len(servers),
		"Claude Code reserves the names of its built-in servers and skips a server that uses one; rename "+strings.Join(servers, ", "))
}
