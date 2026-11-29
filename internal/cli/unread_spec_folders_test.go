package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func writeSpecFolderFile(t *testing.T, root, rel string) {
	t.Helper()
	path := filepath.Join(root, config.SourceBaseDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("name: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadSpecFolderConfig(t *testing.T, root, extra string) *config.Config {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, config.ConfigFileName), []byte("version: 1\ntargets: [claude]\n"+extra), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// A folder one letter away from a spec folder is reported with the name
// it should have. A real spec folder, a folder of the project's own, an
// empty near miss and a hidden folder are not.
func TestUnreadSpecFolders_ReportsOnlyANearMissThatHoldsSpecs(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "")
	writeSpecFolderFile(t, root, "rule/a.md")
	writeSpecFolderFile(t, root, "mcp/deep/b.yaml")
	writeSpecFolderFile(t, root, "rules/ok.md")
	writeSpecFolderFile(t, root, "notes/plan.md")
	writeSpecFolderFile(t, root, "hook/readme.txt")
	writeSpecFolderFile(t, root, ".skill/x.md")

	got, err := unreadSpecFolders(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Path != ".agnostic-ai/mcp/" || got[1].Path != ".agnostic-ai/rule/" {
		t.Fatalf("want mcp/ and rule/ reported, got %+v", got)
	}
	if want := "sync does not read this folder, so its 1 spec file(s) reach no tool; did you mean mcps/?"; got[0].Message != want {
		t.Errorf("message = %q, want %q", got[0].Message, want)
	}
}

// A project that points sources at the folder reads it, so it is not a
// mistake there.
func TestUnreadSpecFolders_AFolderSourcesNamesIsRead(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "sources:\n  rules: .agnostic-ai/rule\n")
	writeSpecFolderFile(t, root, "rule/a.md")
	got, err := unreadSpecFolders(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("want nothing reported, got %+v", got)
	}
}

func TestLintCodes_ExplainsTheMisnamedSpecFolder(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "")
	writeSpecFolderFile(t, root, "skill/x/SKILL.md")
	findings, err := lintUnreadSpecFolders(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "LINT068" || findings[0].Severity != lintWarn {
		t.Fatalf("want one LINT068 warning, got %+v", findings)
	}
	if _, ok := lintCodes["LINT068"]; !ok {
		t.Error("LINT068 has no explain entry")
	}
}
