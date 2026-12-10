package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestStatus_HumanReadable(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	syncCmd := NewRootCmd("test")
	syncCmd.SetArgs([]string{"sync", "-t", "claude"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"status"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	if err := root.Execute(); err != nil {
		t.Fatalf("status failed: %v", err)
	}

	got := out.String()
	if !strings.Contains(got, "Project:") {
		t.Errorf("expected 'Project:' in output, got:\n%s", got)
	}
	if !strings.Contains(got, "Targets:") {
		t.Errorf("expected 'Targets:' in output, got:\n%s", got)
	}
	if !strings.Contains(got, "Last sync:") {
		t.Errorf("expected 'Last sync:' in output, got:\n%s", got)
	}
	if !strings.Contains(got, "Drift:") {
		t.Errorf("expected 'Drift:' in output, got:\n%s", got)
	}
}

func TestStatus_JSON(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	syncCmd := NewRootCmd("test")
	syncCmd.SetArgs([]string{"sync", "-t", "claude"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"status", "--json"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	if err := root.Execute(); err != nil {
		t.Fatalf("status --json failed: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("invalid JSON: %v\noutput: %s", err, out.String())
	}
	for _, field := range []string{"project", "layers", "specs", "targets", "last_sync", "files_changed_last_sync", "drift_files"} {
		if _, ok := result[field]; !ok {
			t.Errorf("JSON missing field %q; got: %s", field, out.String())
		}
	}
}

func TestStatus_ExitZeroOnDrift(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	syncCmd := NewRootCmd("test")
	syncCmd.SetArgs([]string{"sync", "-t", "claude"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("hand-edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"status"})
	root.SetOut(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Errorf("status must exit 0 even when drifted, got: %v", err)
	}
}

func TestStatus_Drifted_ShowsCount(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	syncCmd := NewRootCmd("test")
	syncCmd.SetArgs([]string{"sync", "-t", "claude"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("hand-edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"status"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	if strings.Contains(got, "in sync") {
		t.Errorf("expected drift in output, got:\n%s", got)
	}
	if !strings.Contains(got, "out of date") {
		t.Errorf("expected 'out of date' in output, got:\n%s", got)
	}
}

func TestStatus_NoStateFile_MtimeFallback(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	syncCmd := NewRootCmd("test")
	syncCmd.SetArgs([]string{"sync", "-t", "claude"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(stateFilePath(".")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"status"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	if err := root.Execute(); err != nil {
		t.Fatalf("status failed: %v", err)
	}

	got := out.String()
	if strings.Contains(got, "unknown") {
		t.Errorf("expected mtime fallback timestamp, got 'unknown':\n%s", got)
	}
	if !strings.Contains(got, "Last sync:") {
		t.Errorf("expected 'Last sync:' in output, got:\n%s", got)
	}
}

func TestStatus_NoStateFile_NoFiles_ShowsUnknown(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"status"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	if err := root.Execute(); err != nil {
		t.Fatalf("status failed: %v", err)
	}

	got := out.String()
	if !strings.Contains(got, "unknown") {
		t.Errorf("expected 'unknown' when no state and no files, got:\n%s", got)
	}
}

func TestFormatSpecCounts_EmptyPointsAtTheFirstSpec(t *testing.T) {
	if got := formatSpecCounts(specCounts{}); !strings.Contains(got, "agnostic-ai new rule <name>") {
		t.Errorf("got %q", got)
	}
}

func TestStatus_JSONLayerPathsUseSlashes(t *testing.T) {
	nested := filepath.FromSlash("team/.agnostic-ai") + "/"
	root := NewRootCmd("test")
	out := &bytes.Buffer{}
	root.SetOut(out)
	err := printStatusJSON(root, &statusResult{Layers: []layerInfo{{Name: "team", Path: nested}}})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Layers []struct {
			Path string `json:"path"`
		} `json:"layers"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if len(got.Layers) != 1 || got.Layers[0].Path != "team/.agnostic-ai/" {
		t.Errorf("layer path: want team/.agnostic-ai/, got %+v", got.Layers)
	}
}

func TestBuildLayerInfos_ShowsASourceUnderADotDotFolderRelative(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{Sources: config.Sources{Agents: "..data/agents"}}
	infos, err := buildLayerInfos(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range infos {
		if info.Name == layerNameProject {
			if want := "..data/"; info.Path != want {
				t.Errorf("project layer path = %q, want %q", info.Path, want)
			}
			return
		}
	}
	t.Fatalf("no project layer in %v", infos)
}

func TestFormatSpecCounts_UsesTheSingularForOne(t *testing.T) {
	got := formatSpecCounts(specCounts{Rules: 1, Agents: 2, Skills: 1, Hooks: 1, MCPs: 1, Commands: 1, Settings: 1, Reviews: 1, Environments: 1, Ignores: 1})
	want := "1 rule, 2 agents, 1 skill, 1 hook, 1 mcp, 1 command, 1 settings, 1 review, 1 environment, 1 ignore"
	if got != want {
		t.Errorf("formatSpecCounts = %q, want %q", got, want)
	}
	if got := formatSpecCounts(specCounts{MCPs: 3, Settings: 2}); got != "3 mcps, 2 settings" {
		t.Errorf("formatSpecCounts = %q", got)
	}
}

func gatherStatus(projectRoot string, outputs ...runOutput) (*statusResult, error) {
	return gatherStatusWithRequirements(projectRoot, requirementOptions{}, outputs...)
}
