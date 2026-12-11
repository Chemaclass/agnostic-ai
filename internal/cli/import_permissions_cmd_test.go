package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// defaultModel and defaultThinkingLevel come back as the portable
// model and effort, so a re-sync writes the same file.
func TestImportAugment_ReadsDefaultModelAndEffort(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\n")
	native := `{"defaultModel":"sonnet-4","defaultThinkingLevel":"high"}`
	writeFile(t, ".augment/settings.json", native)

	if _, err := runCLI(t, "import", "augment"); err != nil {
		t.Fatalf("import: %v", err)
	}
	got := readFile(t, ".agnostic-ai/settings/permissions-augment.yaml")
	if !strings.Contains(got, "augment: sonnet-4") || !strings.Contains(got, "effort: high") {
		t.Errorf("settings spec = %q, want model and effort", got)
	}
	runSyncOK(t)
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, ".augment/settings.json")), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["defaultModel"] != "sonnet-4" || doc["defaultThinkingLevel"] != "high" {
		t.Errorf("settings.json after sync = %v", doc)
	}
	if _, err := runCLI(t, "sync", "--check"); err != nil {
		t.Errorf("sync --check: %v", err)
	}
}

// A later settings spec that sets another model would win over the
// imported one, so the native value stays under x-augment.
func TestImportAugment_KeepsAConflictingModelUnderXAugment(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\n")
	writeFile(t, ".agnostic-ai/settings/team.yaml", "model:\n  augment: opus-4\n")
	writeFile(t, ".augment/settings.json", `{"defaultModel":"sonnet-4"}`)

	if _, err := runCLI(t, "import", "augment"); err != nil {
		t.Fatalf("import: %v", err)
	}
	got := readFile(t, ".agnostic-ai/settings/permissions-augment.yaml")
	if !strings.Contains(got, "x-augment:") || !strings.Contains(got, "defaultModel: sonnet-4") || strings.Contains(got, "model:\n") {
		t.Errorf("settings spec = %q, want the model under x-augment", got)
	}
	runSyncOK(t)
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, ".augment/settings.json")), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["defaultModel"] != "sonnet-4" {
		t.Errorf("defaultModel after sync = %v, want the native sonnet-4", doc["defaultModel"])
	}
}

// A model other specs already resolve to is not written again.
func TestImportAugment_DropsAModelOtherSpecsAlreadySet(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\n")
	writeFile(t, ".agnostic-ai/settings/team.yaml", "model: sonnet-4\n")
	writeFile(t, ".augment/settings.json", `{"defaultModel":"sonnet-4","toolPermissions":[{"toolName":"read","permission":{"type":"allow"}}]}`)

	if _, err := runCLI(t, "import", "augment"); err != nil {
		t.Fatalf("import: %v", err)
	}
	if got := readFile(t, ".agnostic-ai/settings/permissions-augment.yaml"); strings.Contains(got, "sonnet-4") {
		t.Errorf("settings spec = %q, want no repeated model", got)
	}
}

// An ask-user rule comes back as the portable ask list, and sync writes
// the same rule again.
func TestImportAugment_ReadsAskUserRulesBack(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\n")
	writeFile(t, ".augment/settings.json", `{"toolPermissions":[{"toolName":"write","permission":{"type":"ask-user"}},{"toolName":"read","permission":{"type":"allow"}}]}`)

	if _, err := runCLI(t, "import", "augment"); err != nil {
		t.Fatalf("import: %v", err)
	}
	got := readFile(t, ".agnostic-ai/settings/permissions-augment.yaml")
	if !strings.Contains(got, "ask:\n        - write\n") {
		t.Errorf("settings spec = %q, want write in the ask list", got)
	}
	runSyncOK(t)
	var doc struct {
		ToolPermissions []map[string]any `json:"toolPermissions"`
	}
	if err := json.Unmarshal([]byte(readFile(t, ".augment/settings.json")), &doc); err != nil {
		t.Fatal(err)
	}
	first := doc.ToolPermissions[0]
	if first["toolName"] != "write" || first["permission"].(map[string]any)["type"] != "ask-user" {
		t.Errorf("toolPermissions after sync = %v", doc.ToolPermissions)
	}
	if _, err := runCLI(t, "sync", "--check"); err != nil {
		t.Errorf("sync --check: %v", err)
	}
}
