package conversations

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunBrief_ReadsAndStartsABriefOnWindows(t *testing.T) {
	saved := shellSystem
	t.Cleanup(func() { shellSystem = saved })
	start := newFakeStart(t, ghosttyChain(), "codex")
	if _, err := start.starter.Start(context.Background(), request(ToolCodex, "Write the notes")); err != nil {
		t.Fatal(err)
	}
	id := tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
	shellSystem = "windows"
	runner := BriefRunner{
		BriefsDir: start.starter.BriefsDir,
		LookPath:  func(string) (string, error) { return filepath.Join(t.TempDir(), "codex.exe"), nil },
		Exec:      ExecTool,
		Environ:   os.Environ,
	}

	for range 2 {
		if err := runner.Run(id); err == nil {
			t.Fatal("a missing codex.exe started")
		}
		if files := briefFiles(t, start.starter.BriefsDir); len(files) != 1 {
			t.Fatalf("briefs %q, want the brief kept", files)
		}
	}
}
