package importer

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestImportNeutralToolNames_ChangesOnlyExactMappings(t *testing.T) {
	input := "---\nname: a\ntools: [Read(src/**), Edit, WebFetch, Grep]\n---\n\nBody.\n"
	got := importNeutralToolNames(input, "tools", true)
	if !strings.Contains(got, "can: [read(src/**), edit, WebFetch, Grep]") || !strings.HasSuffix(got, "\n\nBody.\n") {
		t.Errorf("import = %s", got)
	}
}

func TestImportNeutralToolNames_ScalarKeepsCommandCommas(t *testing.T) {
	input := "---\nname: review\nallowed-tools: 'Read, Bash(git log --format=%h,%s)'\n---\n\nBody.\n"
	got := importNeutralToolNames(input, "allowed-tools", false)
	entry, err := spec.ParseMarkdownBytes(spec.KindSkill, []byte(got))
	if err != nil {
		t.Fatal(err)
	}
	if want := "read, shell(git log --format=%h,%s)"; entry.Meta["allowed-tools"] != want {
		t.Errorf("import = %v; want %s", entry.Meta["allowed-tools"], want)
	}
}
