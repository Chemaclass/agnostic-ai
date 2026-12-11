package cli

import (
	"testing"
)

const entrypointListFence = "- Example\n\n    ~~~\n    @AGENTS.md\n  ~~~\n\n"

func TestImportsAgents_FindsAnImportAfterAListFence(t *testing.T) {
	if importsAgents(entrypointListFence) || !importsAgents(entrypointListFence+"@AGENTS.md\n") {
		t.Error("only the import outside the list's example should count")
	}
}
