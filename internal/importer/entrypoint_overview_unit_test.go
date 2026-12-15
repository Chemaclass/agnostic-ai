package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestMirrorMainFile_StripsTargetOverview(t *testing.T) {
	dir := testutil.TempCwd(t)
	body := "# Project\n\nBody.\n"
	appendix := adapters.RenderTargetOverview([]adapters.TargetArtifacts{{
		Target:    "claude",
		Artifacts: []adapters.NativeArtifact{{Label: "Rules", Location: ".claude/rules/"}},
	}})
	withAppendix := adapters.AppendTargetOverview(body, appendix)
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(withAppendix), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := mirrorMainFile(dir, "CLAUDE.md")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != mirrorWritten {
		t.Fatal("mirrorMainFile reported nothing written")
	}
	data, err := os.ReadFile(filepath.Join(dir, AgnosticMainFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), overviewMarker) {
		t.Errorf("AGNOSTIC_AI.md still carries the overview appendix:\n%s", data)
	}
	if !strings.Contains(string(data), "Body.") {
		t.Errorf("AGNOSTIC_AI.md lost the canonical body:\n%s", data)
	}
}
