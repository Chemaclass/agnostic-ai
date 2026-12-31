package approvals_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestKiroAskRuleFiles_JunctionedAgentFolder(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	agents := filepath.Join(home, "agents")
	writeFile(t, filepath.Join(outside, "deep", "planner.md"), kiroAskProfile)
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(agents, "team"), outside).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v\n%s", err, out)
	}
	if ask, err := kiroAsk(home, ""); !ask || err != nil {
		t.Errorf("ask %v err %v; want the ask rule found", ask, err)
	}
}
