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

	got := unreadSpecFolders(root, cfg)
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
	got := unreadSpecFolders(root, cfg)
	if len(got) != 0 {
		t.Errorf("want nothing reported, got %+v", got)
	}
}

func TestLintCodes_ExplainsTheMisnamedSpecFolder(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "")
	writeSpecFolderFile(t, root, "skill/x/SKILL.md")
	findings := lintUnreadSpecFolders(root, cfg)
	if len(findings) != 1 || findings[0].Code != "LINT068" || findings[0].Severity != lintWarn {
		t.Fatalf("want one LINT068 warning, got %+v", findings)
	}
	if _, ok := lintCodes["LINT068"]; !ok {
		t.Error("LINT068 has no explain entry")
	}
}

// A folder a nested source lives in is read, a name two edits away is
// the project's own, and a folder sync cannot open is skipped.
func TestUnreadSpecFolders_LeavesOutFoldersThatAreNotAMistake(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "sources:\n  rules: .agnostic-ai/skill/rules\n")
	writeSpecFolderFile(t, root, "skill/rules/a.md")
	writeSpecFolderFile(t, root, "events/launch.md")
	writeSpecFolderFile(t, root, "hook/locked/x.yaml")
	locked := filepath.Join(root, config.SourceBaseDir, "hook", "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	got := unreadSpecFolders(root, cfg)
	for _, u := range got {
		if u.Path != ".agnostic-ai/hook/" {
			t.Errorf("unexpected finding %+v", u)
		}
	}
}

// Where file names ignore case, Rules/ is the folder sync reads.
func TestUnreadSpecFolders_ACaseOnlyDifferenceThatSyncReadsIsNotReported(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "")
	writeSpecFolderFile(t, root, "Rules/a.md")
	_, err := os.Stat(filepath.Join(root, config.SourceBaseDir, "rules"))
	ignoresCase := err == nil
	got := unreadSpecFolders(root, cfg)
	if ignoresCase && len(got) != 0 {
		t.Errorf("sync reads Rules/ here, got %+v", got)
	}
	if !ignoresCase && len(got) != 1 {
		t.Errorf("sync does not read Rules/ here, got %+v", got)
	}
}

func TestOneEditApart(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"rule", "rules", true}, {"mcp", "mcps", true}, {"hokks", "hooks", true}, {"rules", "rules", true}, {"events", "agents", false}, {"ru", "rules", false}} {
		if got := oneEditApart(c.a, c.b); got != c.want {
			t.Errorf("oneEditApart(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// Only a file the right folder's loader takes counts, so the rename the
// finding offers always helps. A source set by absolute path is read.
func TestUnreadSpecFolders_CountsOnlyFilesTheRenameWouldLoad(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "")
	writeSpecFolderFile(t, root, "mcp/README.md")
	writeSpecFolderFile(t, root, "mcp/server.yml")
	if got := unreadSpecFolders(root, cfg); len(got) != 0 {
		t.Errorf("mcps/ loads neither file, got %+v", got)
	}
	writeSpecFolderFile(t, root, "mcp/server.yaml")
	if got := unreadSpecFolders(root, cfg); len(got) != 1 {
		t.Errorf("want mcp/ reported for server.yaml, got %+v", got)
	}

	abs := t.TempDir()
	writeSpecFolderFile(t, abs, "rule/build.md")
	absCfg := loadSpecFolderConfig(t, abs, "sources:\n  commands: "+filepath.ToSlash(filepath.Join(abs, config.SourceBaseDir, "rule"))+"\n")
	if got := unreadSpecFolders(abs, absCfg); len(got) != 0 {
		t.Errorf("sync reads rule/ as commands, got %+v", got)
	}
}

// A source rooted at the base folder reads every folder under it.
func TestUnreadSpecFolders_ASourceAboveADotPrefixedProjectReadsEverything(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "..cache")
	cfg := &config.Config{Sources: config.Sources{
		Agents: parent,
		Rules:  filepath.Join(config.SourceBaseDir, "rules"),
	}}
	writeSpecFolderFile(t, root, "rule/a.md")
	if got := unreadSpecFolders(root, cfg); len(got) != 0 {
		t.Errorf("the parent source already reads this folder: %+v", got)
	}
}

func TestUnreadSpecFolders_ASourceRootedAtTheBaseReadsEverything(t *testing.T) {
	root := t.TempDir()
	cfg := loadSpecFolderConfig(t, root, "sources:\n  commands: .agnostic-ai\n")
	writeSpecFolderFile(t, root, "rule/build.md")
	if got := unreadSpecFolders(root, cfg); len(got) != 0 {
		t.Errorf("sync reads rule/build.md as a command, got %+v", got)
	}
}
