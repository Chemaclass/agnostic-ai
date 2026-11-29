package cli

import (
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// importSummaryKinds is the order every import summary lists kinds in,
// with the noun each count takes.
var importSummaryKinds = []struct {
	kind spec.Kind
	noun string
}{
	{spec.KindRule, "rule"},
	{spec.KindAgent, "agent"},
	{spec.KindSkill, "skill"},
	{spec.KindCommand, "command"},
	{spec.KindHook, "hook"},
	{spec.KindMCP, "MCP server"},
	{spec.KindSettings, "settings spec"},
	{spec.KindReview, "review"},
	{spec.KindEnvironment, "environment"},
	{spec.KindIgnore, "ignore file"},
}

// importKindCounts is what one importer read, per kind.
type importKindCounts = map[spec.Kind]int

// importSummaryLine is the one line an importer ends with: the kinds it
// read something of, in a fixed order, or that source held nothing. The
// counts are what the importer read, so a re-import counts specs it
// leaves unchanged too. note, when set, follows in brackets.
func importSummaryLine(counts importKindCounts, source, note string) string {
	var parts []string
	for _, k := range importSummaryKinds {
		if n := counts[k.kind]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s%s", n, k.noun, plural(n)))
		}
	}
	line := "imported " + strings.Join(parts, ", ")
	if len(parts) == 0 {
		line = "nothing to import"
		if source != "" {
			line += " from " + source
		}
	}
	if note != "" {
		line += " (" + note + ")"
	}
	return line + "\n"
}

// printImportSummary prints importSummaryLine for the source now
// importing. A preview imported nothing, so it prints no such line.
func printImportSummary(counts importKindCounts, note string) {
	if importSandbox != "" {
		return
	}
	summaryf("%s", importSummaryLine(counts, importScopeTarget, note))
}
