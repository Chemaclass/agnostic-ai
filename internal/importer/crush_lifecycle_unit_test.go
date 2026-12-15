package importer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportCrush_LifecycleAliasesStayNative(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"session_start":[{"name":"start","command":"echo start"}],"tUrN_eNd":[{"name":"end","command":"echo end"}]}}`)
	hooksDir := filepath.Join(dir, ".agnostic-ai", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if n, err := importCrushHooks(dir, hooksDir); err != nil || n != 2 {
		t.Fatalf("imported %d hooks: %v", n, err)
	}
	for name, event := range map[string]string{"start": "SessionStart", "end": "TurnEnd"} {
		if got := readFile(t, filepath.Join(hooksDir, name+".yaml")); !strings.Contains(got, "event: "+event) {
			t.Errorf("%s lost native event: %s", name, got)
		}
	}
}

func TestImportCrush_RejectsLifecycleMatcherBeforeWritingSpecs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"PreToolUse":[{"command":"echo valid"}],"SessionStart":[{"matcher":"^bash$","command":"echo invalid"}]}}`)
	hooksDir := filepath.Join(dir, ".agnostic-ai", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if n, err := importCrushHooks(dir, hooksDir); n != 0 || err == nil || !strings.Contains(err.Error(), "crush.json") || !strings.Contains(err.Error(), "SessionStart") || !strings.Contains(err.Error(), "matcher") {
		t.Errorf("expected invalid native matcher rejected before import, got %d, %v", n, err)
	}
	if files, err := os.ReadDir(hooksDir); err != nil || len(files) != 0 {
		t.Errorf("invalid native config wrote hook specs: %v, %v", files, err)
	}
}

func TestImportCrush_FilenameCollisionKeepsExistingHook(t *testing.T) {
	dir := t.TempDir()
	last := crushHookEntry{Name: "audit", Command: "echo start", Timeout: 2}
	identity, err := json.Marshal(last)
	if err != nil {
		t.Fatal(err)
	}
	name := HookSpecName("SessionStart", "", []string{string(identity)})
	first := crushHookEntry{Name: name, Command: "echo other"}
	hooks := []crushHookEntry{first, {Name: "audit", Command: "echo start", Timeout: 1}, last}
	body, err := json.Marshal(map[string]any{"hooks": map[string]any{"SessionStart": hooks}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "crush.json"), string(body))
	dst := filepath.Join(dir, ".agnostic-ai/hooks")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dst, name+".yaml")
	if _, err := importCrushHooks(dir, dst); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("filename collision must diagnose the conflicting path: %v", err)
	}
	if !matchingCrushHook(path, "SessionStart", first) {
		t.Errorf("filename collision overwrote another native identity: %s", readFile(t, path))
	}
}
