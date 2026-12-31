package approvals_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/approvals"
)

const kiroAskProfile = "---\npermissions:\n  rules:\n    - capability: shell\n      effect: ask\n---\nBody\n"

func kiroAsk(root, cwd string) (bool, error) {
	files, err := approvals.KiroAskRuleFiles(root, cwd)
	if err != nil {
		return false, err
	}
	return approvals.KiroHasAskRule(files)
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestKiroAskRuleFiles_AgentSubfolders(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, home, repo, outside string){
		"project": func(t *testing.T, _, repo, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(repo, ".kiro", "agents", "team", "planner.md"), kiroAskProfile)
		},
		"user, two deep": func(t *testing.T, home, _, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(home, "agents", "a", "b", "planner.md"), kiroAskProfile)
		},
		"extension in capitals": func(t *testing.T, home, _, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(home, "agents", "team", "planner.MD"), kiroAskProfile)
		},
		"linked folder": func(t *testing.T, home, _, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "deep", "planner.md"), kiroAskProfile)
			link(t, outside, filepath.Join(home, "agents", "linked"))
		},
		"linked folder with a profile extension": func(t *testing.T, home, _, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "planner.md"), kiroAskProfile)
			link(t, outside, filepath.Join(home, "agents", "team.md"))
		},
		"linked agents folder": func(t *testing.T, _, repo, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "team", "planner.md"), kiroAskProfile)
			link(t, outside, filepath.Join(repo, ".kiro", "agents"))
		},
		"linked file": func(t *testing.T, home, _, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "planner"), kiroAskProfile)
			link(t, filepath.Join(outside, "planner"), filepath.Join(home, "agents", "team", "planner.md"))
		},
		"beside a link loop": func(t *testing.T, home, _, _ string) {
			t.Helper()
			agents := filepath.Join(home, "agents")
			link(t, agents, filepath.Join(agents, "a", "back"))
			link(t, filepath.Join(agents, "a"), filepath.Join(agents, "z", "to-a"))
			link(t, filepath.Join(agents, "z"), filepath.Join(agents, "a", "to-z"))
			writeFile(t, filepath.Join(agents, "z", "planner.md"), kiroAskProfile)
		},
	} {
		t.Run(name, func(t *testing.T) {
			home, repo := t.TempDir(), t.TempDir()
			setup(t, home, repo, t.TempDir())
			if ask, err := kiroAsk(home, filepath.Join(repo, "sub")); !ask || err != nil {
				t.Errorf("ask %v err %v; want the ask rule found", ask, err)
			}
		})
	}
}

func TestKiroAskRuleFiles_LinksThatHoldNoRule(t *testing.T) {
	home := t.TempDir()
	agents := filepath.Join(home, "agents")
	link(t, filepath.Join(home, "gone"), filepath.Join(agents, "dangling.md"))
	link(t, filepath.Join(home, "gone"), filepath.Join(agents, "dangling"))
	link(t, agents, filepath.Join(agents, "team", "back"))
	writeFile(t, filepath.Join(home, "notes"), kiroAskProfile)
	link(t, filepath.Join(home, "notes"), filepath.Join(agents, "notes.txt"))
	if ask, err := kiroAsk(home, ""); ask || err != nil {
		t.Errorf("ask %v err %v; want neither", ask, err)
	}
}

func TestKiroAskRuleFiles_DoubtIsAnError(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, agents string){
		"link to itself": func(t *testing.T, agents string) {
			t.Helper()
			link(t, "self", filepath.Join(agents, "self"))
		},
		"unreadable subfolder": func(t *testing.T, agents string) {
			t.Helper()
			if runtime.GOOS == "windows" || os.Geteuid() == 0 {
				t.Skip("needs Unix permissions")
			}
			locked := filepath.Join(agents, "team")
			writeFile(t, filepath.Join(locked, "planner.md"), kiroAskProfile)
			if err := os.Chmod(locked, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		},
		"too many entries": func(t *testing.T, agents string) {
			t.Helper()
			for _, dir := range []string{"a", "b"} {
				writeFile(t, filepath.Join(agents, dir, "0"), "")
				for i := range 5_000 {
					if err := os.WriteFile(filepath.Join(agents, dir, strconv.Itoa(i)), nil, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			setup(t, filepath.Join(home, "agents"))
			if files, err := approvals.KiroAskRuleFiles(home, ""); err == nil {
				t.Errorf("files %d, want an error", len(files))
			}
		})
	}
}
