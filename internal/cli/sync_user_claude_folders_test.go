package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

type claudeAccounts struct {
	home, source, work, personal string
}

func newClaudeAccounts(t *testing.T) claudeAccounts {
	t.Helper()
	home := t.TempDir()
	a := claudeAccounts{home: home, source: filepath.Join(home, "source"), work: filepath.Join(home, ".claude"), personal: filepath.Join(home, ".claude-personal")}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(envUserRoot, a.source)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	writeFile(t, filepath.Join(a.source, "AGNOSTIC_AI.md"), "Shared instructions.\n")
	writeFile(t, filepath.Join(a.source, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Review code\n---\n\nReview.\n")
	writeFile(t, filepath.Join(a.source, "skills", "ship", "SKILL.md"), "---\nname: ship\ndescription: Ship it\n---\n\nShip.\n")
	writeFile(t, filepath.Join(a.source, "hooks", "guard.yaml"), "event: PreToolUse\nmatcher: Bash\ncommand: guard-env\n")
	writeFile(t, filepath.Join(a.source, "mcps", "docs.yaml"), "name: docs\ncommand: docs-server\n")
	writeFile(t, filepath.Join(a.source, "settings", "model.yaml"), "name: model\nmodel: opus\n")
	return a
}

func (a claudeAccounts) list(t *testing.T, dirs ...string) {
	t.Helper()
	text := "version: 1\ntargets: [claude, codex]\n"
	if len(dirs) > 0 {
		text += "claude-config-dirs: [" + strings.Join(dirs, ", ") + "]\n"
	}
	writeFile(t, filepath.Join(a.source, config.ConfigFileName), text)
}

func (a claudeAccounts) clearSpecs(t *testing.T) {
	t.Helper()
	for _, name := range []string{"AGNOSTIC_AI.md", "agents", "skills", "hooks", "mcps", "settings"} {
		if err := os.RemoveAll(filepath.Join(a.source, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func syncAccounts(t *testing.T, args ...string) string {
	t.Helper()
	out, warnings, err := runUserAgentTest(args...)
	if err != nil {
		t.Fatalf("sync %v: %v\n%s%s", args, err, out, warnings)
	}
	return out + warnings
}

func (a claudeAccounts) mcp(dir string) string {
	if dir == a.work {
		return filepath.Join(a.home, ".claude.json")
	}
	return filepath.Join(dir, ".claude.json")
}

func (a claudeAccounts) wantSynced(t *testing.T, dir string) {
	t.Helper()
	for path, want := range map[string]string{
		filepath.Join(dir, "CLAUDE.md"):                  "Shared instructions.",
		filepath.Join(dir, "agents", "reviewer.md"):      "Review.",
		filepath.Join(dir, "skills", "ship", "SKILL.md"): "Ship.",
		filepath.Join(dir, "settings.json"):              "guard-env",
		a.mcp(dir):                                       "docs-server",
	} {
		data, err := os.ReadFile(path)
		if err != nil || strings.Count(string(data), want) != 1 {
			t.Errorf("%s = %q, %v; want %q once", path, data, err, want)
		}
	}
}

func treeBytes(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.Type().IsRegular() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				out[path] = string(data)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func wantTree(t *testing.T, got, want map[string]string) {
	t.Helper()
	for path, data := range want {
		if got[path] != data {
			t.Errorf("%s = %q, want the original %q", path, got[path], data)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("%s stayed: %q", path, got[path])
		}
	}
}

func (a claudeAccounts) seed(t *testing.T) {
	t.Helper()
	for _, dir := range []string{a.work, a.personal} {
		name := filepath.Base(dir)
		writeFile(t, filepath.Join(dir, "CLAUDE.md"), "# Mine in "+name+"\n")
		writeFile(t, filepath.Join(dir, "settings.json"), "{\n   \"theme\": \""+name+"\",\n   \"hooks\": {}\n}\n")
		writeFile(t, a.mcp(dir), "{ \"account\": \""+name+"\",\n\t\"mcpServers\": { \"mine\": {\"command\": \"x\"} } }\n")
	}
}

func TestSyncUserClaudeFolders_WritesEveryListedFolderAndRestoresEachByteForByte(t *testing.T) {
	for _, seeded := range []bool{true, false} {
		a := newClaudeAccounts(t)
		if seeded {
			a.seed(t)
		}
		before := treeBytes(t, a.work, a.personal, a.mcp(a.work))
		a.list(t, "~/.claude", "~/.claude-personal")
		// The list wins over the variable, so every shell syncs the same.
		t.Setenv("CLAUDE_CONFIG_DIR", a.personal)

		syncAccounts(t)

		a.wantSynced(t, a.work)
		a.wantSynced(t, a.personal)
		if _, err := os.Stat(filepath.Join(a.work, ".claude.json")); err == nil {
			t.Error("the default folder got its own .claude.json, which Claude Code does not read there")
		}
		syncAccounts(t, "--check")
		if out := syncAccounts(t); !strings.Contains(out, "All files up to date") {
			t.Errorf("second sync = %q", out)
		}

		a.clearSpecs(t)
		syncAccounts(t)
		wantTree(t, treeBytes(t, a.work, a.personal, a.mcp(a.work)), before)
	}
}

func TestSyncUserClaudeFolders_KeepsTheEmptyServerMapOfEachFolder(t *testing.T) {
	a := newClaudeAccounts(t)
	writeFile(t, a.mcp(a.work), "{ \"account\": \"work\",\n\"mcpServers\": { } }\n")
	writeFile(t, a.mcp(a.personal), "{ \"account\": \"personal\" }\n")
	before := treeBytes(t, a.mcp(a.work), a.mcp(a.personal))
	// The first sync has no list, so its record moves into the folder's.
	a.list(t)
	syncAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	syncAccounts(t)
	a.wantSynced(t, a.work)
	a.wantSynced(t, a.personal)

	a.clearSpecs(t)
	syncAccounts(t)
	wantTree(t, treeBytes(t, a.mcp(a.work), a.mcp(a.personal)), before)
}

func TestSyncUserClaudeFolders_CleansAFolderThatLeavesTheList(t *testing.T) {
	for _, tc := range []struct {
		name       string
		left       []string
		kept, gone func(a claudeAccounts) string
	}{
		{"second", []string{"~/.claude"}, func(a claudeAccounts) string { return a.work }, func(a claudeAccounts) string { return a.personal }},
		{"first", []string{"~/.claude-personal"}, func(a claudeAccounts) string { return a.personal }, func(a claudeAccounts) string { return a.work }},
		{"list removed", nil, func(a claudeAccounts) string { return a.work }, func(a claudeAccounts) string { return a.personal }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newClaudeAccounts(t)
			a.seed(t)
			before := treeBytes(t, tc.gone(a), a.mcp(tc.gone(a)))
			a.list(t, "~/.claude", "~/.claude-personal")
			syncAccounts(t)

			a.list(t, tc.left...)
			syncAccounts(t)

			a.wantSynced(t, tc.kept(a))
			wantTree(t, treeBytes(t, tc.gone(a), a.mcp(tc.gone(a))), before)
			syncAccounts(t, "--check")
			if state := readAccountsState(t, a); len(state.ClaudeFolders) != len(tc.left) {
				t.Errorf("recorded folders = %v", state.ClaudeFolders)
			}
		})
	}
}

func readAccountsState(t *testing.T, a claudeAccounts) userState {
	t.Helper()
	state, err := loadUserState(filepath.Join(a.source, "state", "global.json"))
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestSyncUserClaudeFolders_TakesOverWhatAOneFolderSyncWrote(t *testing.T) {
	for _, first := range []string{"", "personal"} {
		t.Run("first="+first, func(t *testing.T) {
			a := newClaudeAccounts(t)
			a.seed(t)
			before := treeBytes(t, a.work, a.personal, a.mcp(a.work))
			a.list(t)
			if first != "" {
				t.Setenv("CLAUDE_CONFIG_DIR", a.personal)
			}
			syncAccounts(t)
			t.Setenv("CLAUDE_CONFIG_DIR", "")

			a.list(t, "~/.claude", "~/.claude-personal")
			syncAccounts(t)
			a.wantSynced(t, a.work)
			a.wantSynced(t, a.personal)
			if state := readAccountsState(t, a); len(state.Skills["claude"])+len(state.Settings["claude"]) != 0 || len(state.ClaudeFolders) != 2 {
				t.Errorf("state keeps claude outside its folders: %+v", state)
			}

			a.clearSpecs(t)
			syncAccounts(t)
			wantTree(t, treeBytes(t, a.work, a.personal, a.mcp(a.work)), before)
		})
	}
}

func TestSyncUserClaudeFolders_LeavesThemAloneWhenClaudeIsNotSelected(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	syncAccounts(t)
	before := readAccountsState(t, a)
	files := treeBytes(t, a.work, a.personal)

	writeFile(t, filepath.Join(a.source, "AGNOSTIC_AI.md"), "Changed.\n")
	syncAccounts(t, "--only", "codex")

	wantTree(t, treeBytes(t, a.work, a.personal), files)
	want, _ := json.Marshal(before.ClaudeFolders)
	if got, _ := json.Marshal(readAccountsState(t, a).ClaudeFolders); string(got) != string(want) {
		t.Errorf("recorded folders changed:\n%s\n%s", got, want)
	}
}

func TestSyncUserClaudeFolders_RemovesSpecsFromEachWhenClaudeIsDropped(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	syncAccounts(t)
	writeFile(t, filepath.Join(a.source, config.ConfigFileName), "version: 1\ntargets: [codex]\nclaude-config-dirs: [~/.claude, ~/.claude-personal]\n")

	syncAccounts(t)

	for _, dir := range []string{a.work, a.personal} {
		for _, path := range []string{"skills/ship", "agents/reviewer.md"} {
			if _, err := os.Stat(filepath.Join(dir, path)); err == nil {
				t.Errorf("%s/%s stayed", dir, path)
			}
		}
	}
}

func TestSyncUserClaudeFolders_KeepsAHandEditInOneFolder(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	syncAccounts(t)
	edited := filepath.Join(a.personal, "agents", "reviewer.md")
	writeFile(t, edited, "mine\n")

	_, _, err := runUserAgentTest()

	if err == nil || !strings.Contains(err.Error(), edited) {
		t.Errorf("sync = %v; want it to stop on %s", err, edited)
	}
}

func TestSyncUserClaudeFolders_SyncsSurfacesSharedThroughALinkOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	for _, order := range [][]string{{"~/.claude", "~/.claude-personal"}, {"~/.claude-personal", "~/.claude"}} {
		for _, left := range []string{"~/.claude", "~/.claude-personal", ""} {
			t.Run(order[0]+" keeps "+left, func(t *testing.T) {
				a := newClaudeAccounts(t)
				a.seed(t)
				if err := os.Mkdir(filepath.Join(a.work, "skills"), 0o755); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"CLAUDE.md", "settings.json", "skills"} {
					if err := os.RemoveAll(filepath.Join(a.personal, name)); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(filepath.Join(a.work, name), filepath.Join(a.personal, name)); err != nil {
						t.Fatal(err)
					}
				}
				before := treeBytes(t, a.work, a.personal, a.mcp(a.work))
				a.list(t, order...)
				syncAccounts(t)
				a.wantSynced(t, a.work)
				a.wantSynced(t, a.personal)
				syncAccounts(t, "--check")

				kept := a.work
				if left == "" {
					a.list(t)
				} else {
					a.list(t, left)
					kept = filepath.Join(a.home, strings.TrimPrefix(left, "~/"))
				}
				syncAccounts(t)
				a.wantSynced(t, kept)
				syncAccounts(t, "--check")

				a.clearSpecs(t)
				syncAccounts(t)
				wantTree(t, treeBytes(t, a.work, a.personal, a.mcp(a.work)), before)
			})
		}
	}
}

func TestSyncUserClaudeFolders_KeepsTheEmptyServerMapOfALinkedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	for _, name := range []string{".claude.json", "settings.json"} {
		t.Run(name, func(t *testing.T) {
			a := newClaudeAccounts(t)
			writeFile(t, a.mcp(a.work), "{ \"account\": \"work\",\n\"mcpServers\": { } }\n")
			target := a.mcp(a.work)
			if name == "settings.json" {
				target = filepath.Join(a.work, name)
				writeFile(t, target, "{ \"theme\": \"dark\" }\n")
				writeFile(t, a.mcp(a.personal), "{ \"account\": \"personal\" }\n")
			}
			if err := os.MkdirAll(a.personal, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(a.personal, name)); err != nil {
				t.Fatal(err)
			}
			before := treeBytes(t, a.work, a.personal, a.mcp(a.work))
			// The folder that only links to the file syncs first, so its
			// record passes to the folder that holds the file.
			a.list(t, "~/.claude-personal")
			syncAccounts(t)
			a.list(t, "~/.claude", "~/.claude-personal")
			syncAccounts(t)
			a.wantSynced(t, a.work)
			a.wantSynced(t, a.personal)

			a.clearSpecs(t)
			syncAccounts(t)
			wantTree(t, treeBytes(t, a.work, a.personal, a.mcp(a.work)), before)
		})
	}
}

func TestSyncUserClaudeFolders_StopsOnABadListOnceFoldersAreRecorded(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	syncAccounts(t)
	files := treeBytes(t, a.work, a.personal)
	a.list(t, "relative")
	for _, args := range [][]string{nil, {"-t", "claude"}} {
		if _, _, err := runUserAgentTest(args...); err == nil || !strings.Contains(err.Error(), "claude-config-dirs") {
			t.Errorf("sync %v = %v; want it to name the key", args, err)
		}
	}
	wantTree(t, treeBytes(t, a.work, a.personal), files)
}

func TestSyncUserClaudeFolders_RefusesTheRecordOfAnotherHome(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	syncAccounts(t)
	files := treeBytes(t, a.work, a.personal)
	other := t.TempDir()
	t.Setenv("HOME", other)
	t.Setenv("USERPROFILE", other)

	if _, _, err := runUserAgentTest(); err == nil || !strings.Contains(err.Error(), "another home") {
		t.Errorf("sync = %v; want it to refuse", err)
	}
	wantTree(t, treeBytes(t, a.work, a.personal), files)
}

func TestExplainUser_NamesEveryClaudeFolder(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	var paths []string
	for _, dir := range []string{a.work, a.personal} {
		paths = append(paths, filepath.Join(dir, "agents", "reviewer.md"))
	}
	cmd := NewRootCmd("test")
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"explain", "--scope", "user", "agents/reviewer.md"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if missing := slices.DeleteFunc(paths, func(path string) bool { return strings.Contains(out.String(), filepath.ToSlash(path)) }); len(missing) > 0 {
		t.Errorf("explain leaves out %v:\n%s", missing, out.String())
	}
}

func TestSyncUserClaudeFolders_KeepsAFolderRenamedToAnotherSpelling(t *testing.T) {
	for _, linked := range []bool{false, true} {
		a := newClaudeAccounts(t)
		a.seed(t)
		before := treeBytes(t, a.personal)
		other := filepath.Join(a.home, ".Claude-Personal")
		if linked {
			if runtime.GOOS == "windows" {
				continue
			}
			other = filepath.Join(a.home, "personal-link")
			if err := os.Symlink(a.personal, other); err != nil {
				t.Fatal(err)
			}
		} else if !sameFile(other, a.personal) {
			t.Log("this disk tells letter case apart")
			continue
		}
		a.list(t, "~/.claude", "~/"+filepath.Base(other))
		syncAccounts(t)

		a.list(t, "~/.claude", "~/.claude-personal")
		syncAccounts(t)
		a.wantSynced(t, a.personal)
		syncAccounts(t, "--check")

		a.clearSpecs(t)
		syncAccounts(t)
		wantTree(t, treeBytes(t, a.personal), before)
	}
}

func TestSyncUserClaudeFolders_SharesALinkWhoseFileDoesNotExistYet(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	a := newClaudeAccounts(t)
	for _, dir := range []string{a.work, a.personal} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../.claude/CLAUDE.md", filepath.Join(a.personal, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	a.list(t, "~/.claude-personal", "~/.claude")

	syncAccounts(t)

	a.wantSynced(t, a.work)
	a.wantSynced(t, a.personal)
	syncAccounts(t, "--check")
}

func TestSyncUserClaudeFolders_IgnoresARelativeVariableTheListReplaces(t *testing.T) {
	a := newClaudeAccounts(t)
	a.list(t, "~/.claude", "~/.claude-personal")
	t.Setenv("CLAUDE_CONFIG_DIR", "relative")
	syncAccounts(t)
	a.wantSynced(t, a.work)
	a.wantSynced(t, a.personal)
}

func TestSyncUserClaudeFolders_SweepsASkillFromBeforeSkillRecords(t *testing.T) {
	a := newClaudeAccounts(t)
	gone := filepath.Join(a.work, "skills", "gone", "SKILL.md")
	writeFile(t, gone, "old\n")
	data, err := json.Marshal(map[string]any{"version": 5, "files": []string{gone}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(a.source, "state", "global.json"), string(data))
	a.list(t, "~/.claude")

	syncAccounts(t)

	if _, err := os.Stat(gone); err == nil {
		t.Error("the stale skill stayed")
	}
}
