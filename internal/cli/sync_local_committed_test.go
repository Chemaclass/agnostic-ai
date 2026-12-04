package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const localProbe = "PRIVATE PROBE TEXT."

// committedCloudProject syncs and commits a project that keeps the cloud
// agents' files in Git, with one shared rule, and returns its folder.
func committedCloudProject(t *testing.T) (string, func(args ...string)) {
	t.Helper()
	dir, git := gitRepo(t)
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, gemini]\ngitignore:\n  enabled: true\n  commit: [cloud]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), "Shared instructions.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), "---\nname: style\ndescription: Style.\n---\nKeep it short.\n")
	execCLI(t, "sync")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	return dir, git
}

func gitPorcelain(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git status: %v\n%s", err, out)
	}
	return string(out)
}

// grepTree lists the files under dir, outside .git and the spec source,
// that hold text.
func grepTree(t *testing.T, dir, text string) []string {
	t.Helper()
	var hits []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() && (rel == ".git" || rel == ".agnostic-ai") {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), text) {
			hits = append(hits, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hits
}

func syncCheckErr(t *testing.T) error {
	t.Helper()
	root := NewRootCmd("test")
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"sync", "--check"})
	return root.Execute()
}

func TestSync_LocalLayerStaysOutOfCommittedOutputs(t *testing.T) {
	dir, _ := committedCloudProject(t)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "rules", "probe.md"), "---\nname: probe\ndescription: Probe.\n---\n"+localProbe+"\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "rules", "style.md"), "---\nname: style\n---\n::parent\n\nLOCAL STYLE TEXT.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "AGNOSTIC_AI.md"), "LOCAL INSTRUCTIONS TEXT.\n")
	logBuf := captureLogOut(t)

	execCLI(t, "sync")

	if got := gitPorcelain(t, dir); got != "" {
		t.Errorf("git status after sync with a local layer:\n%s", got)
	}
	for _, text := range []string{localProbe, "LOCAL STYLE TEXT.", "LOCAL INSTRUCTIONS TEXT."} {
		hits := grepTree(t, dir, text)
		if len(hits) == 0 {
			t.Errorf("%q reached no output; it should still reach the ignored ones", text)
		}
		for _, hit := range hits {
			if !gitIgnored(t, dir, hit) {
				t.Errorf("%q landed in %s, which Git does not ignore", text, hit)
			}
		}
	}
	if strings.Contains(logBuf.String(), "to commit") {
		t.Errorf("sync asks to commit a file the local layer no longer touches:\n%s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), ".agnostic-ai/local/rules/probe.md") {
		t.Errorf("sync should name the local spec it keeps out of committed files:\n%s", logBuf.String())
	}

	if err := syncCheckErr(t); err != nil {
		t.Errorf("sync --check with a local layer: %v", err)
	}
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), "---\nname: style\ndescription: Style.\n---\nKeep it shorter.\n")
	if err := syncCheckErr(t); err == nil {
		t.Error("sync --check passed after a shared spec changed without a sync")
	}
}

func TestSync_PersonalLayerStaysOutOfCommittedOutputs(t *testing.T) {
	dir, _ := committedCloudProject(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AGNOSTIC_AI_HOME", "")
	writeFile(t, filepath.Join(home, ".agnostic-ai", "rules", "probe.md"), "---\nname: probe\ndescription: Probe.\n---\n"+localProbe+"\n")
	writeFile(t, filepath.Join(home, ".agnostic-ai", "local", "rules", "style.md"), "---\nname: style\n---\nPERSONAL STYLE TEXT.\n")
	writeFile(t, filepath.Join(home, ".agnostic-ai", "local", "AGNOSTIC_AI.md"), "PERSONAL INSTRUCTIONS TEXT.\n")

	execCLI(t, "sync")

	if got := gitPorcelain(t, dir); got != "" {
		t.Errorf("git status after sync with a personal layer:\n%s", got)
	}
	for _, text := range []string{localProbe, "PERSONAL STYLE TEXT.", "PERSONAL INSTRUCTIONS TEXT."} {
		if hits := grepTree(t, dir, text); len(hits) > 0 {
			t.Errorf("personal text %q reached project files %v", text, hits)
		}
	}
	if err := syncCheckErr(t); err != nil {
		t.Errorf("sync --check with a personal layer: %v", err)
	}
}

func TestDoctor_NamesALocalSpecKeptOutOfCommittedFiles(t *testing.T) {
	dir, _ := committedCloudProject(t)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "local", "rules", "probe.md"), "---\nname: probe\ndescription: Probe.\n---\n"+localProbe+"\n")
	execCLI(t, "sync")

	out, _ := runCLI(t, "doctor", "-t", "claude", "-t", "codex")

	if !strings.Contains(out, ".agnostic-ai/local/rules/probe.md: left out of the files gitignore.commit keeps in Git for claude, codex") {
		t.Errorf("doctor should name the local spec kept out of committed files:\n%s", out)
	}
}

// Each case commits a project, adds local specs that print localProbe,
// and expects a sync that leaves git status clean and the probe only in
// ignored files.
func TestSync_LocalSpecsNeverReachACommittedFile(t *testing.T) {
	localPermissions := map[string]string{".agnostic-ai/local/settings/personal.yaml": "permissions:\n  allow:\n    - Bash(PRIVATE-PROBE-TEXT:*)\n"}
	permissionFiles := []string{".claude/settings.json", ".claude/.agnostic-ai-permissions.json"}
	cases := []struct {
		name, config string
		shared       map[string]string
		local        map[string]string
		personal     []string
		teamOutputs  []string
	}{
		{
			name:     "local permissions with Claude cloud files committed",
			config:   "targets: [claude]\ngitignore:\n  enabled: true\n  commit: [cloud]\n",
			local:    localPermissions,
			personal: permissionFiles,
		},
		{
			name:     "local permissions with instructions committed",
			config:   "targets: [claude]\ngitignore:\n  enabled: true\n  commit: [instructions]\n",
			local:    localPermissions,
			personal: permissionFiles,
		},
		{
			name:     "local Claude permissions with another cloud target",
			config:   "targets: [claude, codex]\ngitignore:\n  enabled: true\n  commit: [cloud]\n",
			local:    localPermissions,
			personal: permissionFiles,
		},
		{
			name:        "local permissions alongside shared permissions",
			config:      "targets: [claude]\ngitignore:\n  enabled: true\n  commit: [instructions]\n",
			shared:      map[string]string{".agnostic-ai/settings/team.yaml": "permissions:\n  allow: [Bash(TEAM-PERMISSION-PROBE)]\n"},
			local:       localPermissions,
			teamOutputs: permissionFiles,
		},
		{
			name:   "a settings spec beside committed hooks",
			config: "targets: [claude]\ngitignore:\n  enabled: true\n  commit: [cloud]\n",
			shared: map[string]string{".agnostic-ai/hooks/fmt.yaml": "name: fmt\nevent: PostToolUse\nmatcher: Edit\ncommand: echo hi\n"},
			local:  localPermissions,
		},
		{
			name:   "a scoped review in a committed scoped AGENTS.md",
			config: "targets: [codex]\ngitignore:\n  enabled: true\n  commit: [cloud]\n",
			shared: map[string]string{".agnostic-ai/rules/api.md": "---\nname: api\ndescription: API.\nscope: svc\n---\nVersion every route.\n", "svc/main.go": "package main\n"},
			local:  map[string]string{".agnostic-ai/local/reviews/api.md": "---\nscope: svc\n---\n\n" + localProbe + "\n"},
		},
		{
			name:   "a scoped rule of a target that shares a committed file",
			config: "targets: [codex, opencode]\ngitignore:\n  enabled: true\n  commit: [cloud]\n",
			shared: map[string]string{".agnostic-ai/rules/api.md": "---\nname: api\ndescription: API.\nscope: svc\n---\nVersion every route.\n", "svc/main.go": "package main\n"},
			local:  map[string]string{".agnostic-ai/local/rules/api.md": "---\nname: api\n---\n::parent\n\n" + localProbe + "\n"},
		},
		{
			name:   "a hook of a target that commits no hooks",
			config: "targets: [claude, cursor]\ngitignore:\n  enabled: true\n  commit: [cloud]\n",
			local:  map[string]string{".agnostic-ai/local/hooks/probe.yaml": "name: probe\nevent: PostToolUse\nmatcher: Edit\ncommand: echo PRIVATE-PROBE-TEXT\ntargets: [cursor]\n"},
		},
		{
			name:   "local instructions with only CLAUDE.md committed",
			config: "targets: [claude, codex]\ngitignore:\n  enabled: true\n  commit: [claude:instructions]\n",
			local:  map[string]string{".agnostic-ai/local/AGNOSTIC_AI.md": localProbe + "\n"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, git := gitRepo(t)
			testutil.Chdir(t, dir)
			silence(t)
			captureLogOut(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n"+tc.config)
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), "Shared instructions.\n")
			for rel, content := range tc.shared {
				writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
			}
			execCLI(t, "sync")
			git("add", "-A")
			git("commit", "-q", "-m", "base")
			for rel, content := range tc.local {
				writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
			}

			execCLI(t, "sync")

			cmd := exec.Command("git", "status", "--porcelain", "--untracked-files=all")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("git status after sync with local specs: %v\n%s", err, out)
			}
			if len(tc.personal) > 0 {
				exclude := readFile(t, filepath.Join(dir, ".git", "info", "exclude"))
				include := readFile(t, filepath.Join(dir, worktreeIncludeFile))
				managed := managedBlockLines(readFile(t, filepath.Join(dir, ".gitignore")))
				for _, path := range tc.personal {
					if got := readFile(t, path); !strings.Contains(got, "PRIVATE-PROBE-TEXT") {
						t.Errorf("local permission was not written to %s", path)
					}
					for _, entry := range []string{"/" + path, "/" + path + ".bak"} {
						if !strings.Contains(exclude, "\n"+entry+"\n") || blockCovers(managed, entry) || strings.Contains(include, entry) {
							t.Errorf("%s should occur only in the personal exclusion file", entry)
						}
					}
				}
			}
			if len(tc.teamOutputs) > 0 {
				managed := managedBlockLines(readFile(t, filepath.Join(dir, ".gitignore")))
				for _, path := range tc.teamOutputs {
					if !blockCovers(managed, "/"+path) {
						t.Errorf("the shared output %s is missing from the managed ignore block", path)
					}
					if got := readFile(t, path); !strings.Contains(got, "TEAM-PERMISSION-PROBE") || !strings.Contains(got, "PRIVATE-PROBE-TEXT") {
						t.Errorf("shared and local permissions should both reach the ignored %s", path)
					}
				}
			}
			for _, probe := range []string{localProbe, "PRIVATE-PROBE-TEXT"} {
				for _, hit := range grepTree(t, dir, probe) {
					if !gitIgnored(t, dir, hit) {
						t.Errorf("%q landed in %s, which Git does not ignore", probe, hit)
					}
				}
			}
			if err := syncCheckErr(t); err != nil {
				t.Errorf("sync --check with local specs: %v", err)
			}
		})
	}
}

func TestSync_RemovingSharedClaudePermissionsStillCleansTheNativeSettings(t *testing.T) {
	dir, _ := gitRepo(t)
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: true\n  commit: [instructions]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "Shared instructions.\n")
	const source = ".agnostic-ai/settings/team.yaml"
	const path = ".claude/settings.json"
	writeFile(t, source, "permissions:\n  allow: [Bash(TEAM-PERMISSION-PROBE)]\n")
	writeFile(t, path, "{\"model\":\"manual\"}\n")
	execCLI(t, "sync")
	if got := readFile(t, path); !strings.Contains(got, "TEAM-PERMISSION-PROBE") {
		t.Fatal("sync did not write the shared permission")
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	execCLI(t, "sync")
	if got := readFile(t, path); strings.Contains(got, "TEAM-PERMISSION-PROBE") || !strings.Contains(got, "manual") {
		t.Errorf("shared permission cleanup changed the wrong keys:\n%s", got)
	}
	if managed := managedBlockLines(readFile(t, ".gitignore")); !blockCovers(managed, "/"+path) {
		t.Errorf("the cleanup write disappeared from the managed ignore block: %v", managed)
	}
	if err := syncCheckErr(t); err != nil {
		t.Errorf("sync --check after shared permission cleanup: %v", err)
	}
}
