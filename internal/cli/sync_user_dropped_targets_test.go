package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSyncUser_TargetDroppedFromConfigLosesItsSkillsAndAgents(t *testing.T) {
	home, source := userAgentTestHome(t)
	config := filepath.Join(source, "agnostic-ai.yaml")
	writeFile(t, filepath.Join(source, "skills", "old-name", "SKILL.md"), "---\nname: old-name\ndescription: Use for tests\n---\nBody.\n")
	writeFile(t, filepath.Join(source, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Review changes\n---\nReview.\n")
	writeFile(t, config, "version: 1\ntargets: [codex, cursor, goose]\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	cursorSkill := filepath.Join(home, ".cursor", "skills", "old-name", "SKILL.md")
	cursorAgent := filepath.Join(home, ".cursor", "agents", "reviewer.md")
	sharedSkill := filepath.Join(home, ".agents", "skills", "old-name", "SKILL.md")
	for _, path := range []string{cursorSkill, cursorAgent, sharedSkill} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("first sync did not write %s: %v", path, err)
		}
	}

	// -t replaces the config for one run, so cursor's files stay.
	if _, _, err := runUserAgentTest("-t", "codex"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cursorSkill); err != nil {
		t.Fatalf("-t run removed an unselected target's skill: %v", err)
	}

	// --only keeps a dropped target's file that a configured target
	// left out of this run still owns in a shared directory.
	writeFile(t, config, "version: 1\ntargets: [codex, cursor, openhands]\n")
	if _, _, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sharedSkill); err != nil {
		t.Errorf("--only run removed a shared skill an unselected target owns: %v", err)
	}
	writeFile(t, config, "version: 1\ntargets: [codex, cursor, goose]\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}

	// A file the user already deleted by hand must not fail the run.
	if err := os.Remove(cursorAgent); err != nil {
		t.Fatal(err)
	}
	writeFile(t, config, "version: 1\ntargets: [codex]\n")
	if _, _, err := runUserAgentTest("--check"); err == nil {
		t.Error("--check reported no drift for a dropped target's files")
	}
	if _, err := os.Stat(cursorSkill); err != nil {
		t.Fatalf("--check removed a file: %v", err)
	}
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{cursorSkill, cursorAgent, filepath.Dir(cursorSkill)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("dropped target kept %s: %v", path, err)
		}
	}
	// goose shared ~/.agents/skills with codex, which still writes it.
	if _, err := os.Stat(sharedSkill); err != nil {
		t.Errorf("shared skill a selected target writes was removed: %v", err)
	}
	if _, _, err := runUserAgentTest("--check"); err != nil {
		t.Fatalf("check after dropping targets: %v", err)
	}
	state, err := loadUserState(filepath.Join(source, "state", "global.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"cursor", "goose"} {
		if _, ok := state.Skills[target]; ok {
			t.Errorf("state still records %s skills", target)
		}
		if _, ok := state.Agents[target]; ok {
			t.Errorf("state still records %s agents", target)
		}
	}
}

func TestSyncUser_SweepKeepsAnotherTargetsFileInsideItsFolders(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".trae", "hooks"))
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, trae]\n")
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Be terse.\n")
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
	writeFile(t, filepath.Join(source, "hooks", "guard.yaml"), "event: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/guard.sh\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	claudeMD := filepath.Join(home, ".trae", "hooks", "CLAUDE.md")
	claudeMCP := filepath.Join(home, ".trae", "hooks", ".claude.json")
	claudeScript := filepath.Join(home, ".trae", "hooks", "hooks", "guard.sh")
	for _, path := range []string{claudeMCP, claudeScript} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("claude run did not write %s: %v", path, err)
		}
	}
	data, err := os.ReadFile(claudeMD)
	if err != nil {
		t.Fatalf("claude run did not write %s: %v", claudeMD, err)
	}
	personal := string(data) + "\nMy own line.\n"
	writeFile(t, claudeMD, personal)

	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(claudeMD)
	if err != nil {
		t.Fatalf("trae run removed claude's instructions file: %v", err)
	}
	if string(got) != personal {
		t.Errorf("trae run changed claude's instructions file:\n%s", got)
	}
	state, err := loadUserState(filepath.Join(source, "state", "global.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{claudeMD, claudeMCP, claudeScript} {
		if !slices.Contains(state.Files, path) {
			t.Errorf("trae run dropped claude's record of %s", path)
		}
	}
	for _, path := range []string{claudeMCP, claudeScript} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("trae run removed claude's file: %v", err)
		}
	}

	traeScript := filepath.Join(home, ".trae", "hooks", "guard.sh")
	if _, err := os.Stat(traeScript); err != nil {
		t.Fatalf("trae run did not write %s: %v", traeScript, err)
	}
	if err := os.Remove(filepath.Join(source, "hooks", "guard.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(traeScript); !os.IsNotExist(err) {
		t.Errorf("trae kept its stale script beside claude's folder: %v", err)
	}
	if _, err := os.Stat(claudeScript); err != nil {
		t.Errorf("trae run removed claude's script: %v", err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(claudeMD); err != nil || string(got) != personal {
		t.Errorf("trae changed or removed claude's old instructions: %q, %v", got, err)
	}
	if _, err := os.Stat(claudeScript); err != nil {
		t.Errorf("trae run removed claude's old script: %v", err)
	}
}

func TestSyncUser_SweepWithoutPerTargetRecordsRemovesStaleFiles(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".trae", "hooks"))
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, trae]\n")
	stale := filepath.Join(home, ".trae", "skills", "gone", "SKILL.md")
	writeFile(t, stale, "Old skill.\n")
	claudeMD := filepath.Join(home, ".trae", "hooks", "CLAUDE.md")
	writeFile(t, claudeMD, "My own file.\n")
	statePath := filepath.Join(source, "state", "global.json")
	old, err := json.Marshal(userState{Version: userStateVersion, Files: []string{stale, claudeMD}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, statePath, string(old))

	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("sweep kept a stale skill in trae's own folder: %v", err)
	}
	if _, err := os.Stat(claudeMD); err != nil {
		t.Errorf("sweep removed claude's instructions file: %v", err)
	}
	state, err := loadUserState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(state.Files, stale) {
		t.Errorf("state still records %s", stale)
	}
}

func TestSyncUser_SweepKeepsScriptsOfTheExcludedTarget(t *testing.T) {
	for _, tc := range []struct{ name, legacy string }{
		{"both targets recorded their scripts", ""},
		{"excluded target recorded only hook entries", "claude"},
		{"selected target recorded only hook entries", "trae"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			home = filepath.Join(home, "home with spaces")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".trae"))
			writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, trae]\n")
			writeFile(t, filepath.Join(source, "scripts", "guard task.sh"), "#!/bin/sh\nexit 0\n")
			hook := filepath.Join(source, "hooks", "guard.yaml")
			writeFile(t, hook, "event: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/guard\\ task.sh\n")
			for _, target := range []string{"claude", "trae"} {
				if _, _, err := runUserAgentTest("--only", target); err != nil {
					t.Fatal(err)
				}
			}
			if tc.legacy != "" {
				path := filepath.Join(source, "state", "global.json")
				state, err := loadUserState(path)
				if err != nil {
					t.Fatal(err)
				}
				delete(state.HookFiles, tc.legacy)
				data, err := json.Marshal(state)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, path, string(data))
			}
			if err := os.Remove(hook); err != nil {
				t.Fatal(err)
			}

			script := filepath.Join(home, ".trae", "hooks", "guard task.sh")
			if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(script); err != nil {
				t.Errorf("trae removed the script still used by claude: %v", err)
			}
			if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(script); !os.IsNotExist(err) {
				t.Errorf("claude kept the script after the last reference was removed: %v", err)
			}
		})
	}
}

func TestSyncUser_SweepRemovesItsOwnScriptInsideAnotherTargetsFolder(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".trae", "hooks"))
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, trae]\n")
	writeFile(t, filepath.Join(source, "scripts", "hooks", "guard.sh"), "#!/bin/sh\nexit 0\n")
	hook := filepath.Join(source, "hooks", "guard.yaml")
	writeFile(t, hook, "event: PreToolUse\nmatcher: Bash\ntargets: [trae]\ncommand: .agnostic-ai/scripts/hooks/guard.sh\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(home, ".trae", "hooks", "hooks", "guard.sh")
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(script); err != nil {
		t.Errorf("claude removed the script still used by trae: %v", err)
	}
	path := filepath.Join(source, "state", "global.json")
	state, err := loadUserState(path)
	if err != nil {
		t.Fatal(err)
	}
	delete(state.HookFiles, "trae")
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(script); !os.IsNotExist(err) {
		t.Errorf("trae kept its stale script: %v", err)
	}
}

func TestSyncUser_SweepKeepsScriptsReferencedFromTheOldConfigRoot(t *testing.T) {
	home, source := userAgentTestHome(t)
	oldRoot := filepath.Join(home, ".old-claude")
	newRoot := filepath.Join(home, ".new-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", oldRoot)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
	writeFile(t, filepath.Join(source, "hooks", "guard.yaml"), "event: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/guard.sh\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", newRoot)
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{oldRoot, newRoot} {
		if _, err := os.Stat(filepath.Join(root, "hooks", "guard.sh")); err != nil {
			t.Errorf("claude's hooks in %s have no script: %v", root, err)
		}
	}
}

func TestSyncUser_SweepRemovesAStaleRuleNamedLikeInstructions(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [augment]\n")
	rule := filepath.Join(source, "rules", "AGENTS.md")
	writeFile(t, rule, "Be terse.\n")
	if _, _, err := runUserAgentTest("--only", "augment"); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(home, ".augment", "rules", "AGENTS.md")
	if _, err := os.Stat(output); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rule); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "augment"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Errorf("augment kept its stale rule: %v", err)
	}
}
