package importer

import (
	"strings"
	"testing"
)

func TestImportKimi_ReadsCRLFFrontmatter(t *testing.T) {
	data, err := normalizeKimiMarkdown("skill", []byte("---\r\nname: check\r\ndescription: Check changes\r\ndisableModelInvocation: true\r\n---\r\nCheck changes.\r\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "disable-model-invocation: true") || !strings.Contains(string(data), "Check changes.") {
		t.Errorf("CRLF native skill changed: %s", data)
	}
}
