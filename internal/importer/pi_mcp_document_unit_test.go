package importer

import (
	"testing"
)

func TestPiMCPMap_StateWithoutPiRemainsEmpty(t *testing.T) {
	for _, document := range []string{`{}`, `{"mcp":null}`, `{"mcp":{}}`, `{"mcp":{"pi":null}}`} {
		got, err := PiMCPMap("global.json", []byte(document), "mcp", "pi")
		if err != nil || len(got) != 0 {
			t.Errorf("%s: got %v %v", document, got, err)
		}
	}
}
