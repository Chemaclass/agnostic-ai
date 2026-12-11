package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// import, then sync, writes an environment.json with the same keys and
// values as the hand-written one.
func TestImportFromCursor_EnvironmentJSONSurvivesSync(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	original := `{
  // Cloud agents need computer use
  "install": "bash .cursor/cloud-agent/install.sh", // one script
  "snapshot": "snapshot-1",
  "ports": [{"name": "web", "port": 3000}],
  "env": {"NODE_ENV": "development"},
  "terminals": [{"name": "dev", "command": "npm run dev"}],
  "agentCanUpdateSnapshot": false
}
`
	writeFile(t, filepath.Join(".cursor", "environment.json"), original)
	want := map[string]any{
		"install":                "bash .cursor/cloud-agent/install.sh",
		"snapshot":               "snapshot-1",
		"ports":                  []any{map[string]any{"name": "web", "port": float64(3000)}},
		"env":                    map[string]any{"NODE_ENV": "development"},
		"terminals":              []any{map[string]any{"name": "dev", "command": "npm run dev"}},
		"agentCanUpdateSnapshot": false,
	}

	for _, args := range [][]string{{"import", "cursor"}, {"sync"}} {
		root := NewRootCmd("test")
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(".cursor", "environment.json"))), &got); err != nil {
		t.Fatalf("synced environment.json: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("synced environment.json = %v, want %v", got, want)
	}
}
