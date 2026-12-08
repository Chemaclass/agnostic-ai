package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSyncUser_TraeCommands(t *testing.T) {
	home, source := userAgentTestHome(t)
	specPath := filepath.Join(source, "commands", "ship.md")
	writeFile(t, specPath, "---\ndescription: Ship the change\n---\nRun the release checklist.\n")
	mine := filepath.Join(home, ".trae", "commands", "mine.md")
	writeFile(t, mine, "my own command\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".trae", "commands", "ship.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: ship", "description: Ship the change", "Run the release checklist."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("command file lacks %q:\n%s", want, data)
		}
	}
	if _, _, err := runUserAgentTest("--only", "trae", "--check"); err != nil {
		t.Errorf("second run reports a change: %v", err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("removing the spec left %s: %v", file, err)
	}
	if got, _ := os.ReadFile(mine); string(got) != "my own command\n" {
		t.Errorf("hand-written command changed: %q", got)
	}
}

func TestSyncUser_TraeCommandsStopOnHandWrittenFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship\n---\nGo.\n")
	mine := filepath.Join(home, ".trae", "commands", "ship.md")
	writeFile(t, mine, "hand written\n")
	_, _, err := runUserAgentTest("--only", "trae")
	if err == nil {
		t.Fatal("sync overwrote a hand-written command")
	}
	if !strings.Contains(err.Error(), "unmanaged user-level spec collision") || !strings.Contains(err.Error(), mine) {
		t.Errorf("want the collision on %s, got %v", mine, err)
	}
	if got, _ := os.ReadFile(mine); string(got) != "hand written\n" {
		t.Errorf("hand-written command changed: %q", got)
	}
}

func TestSyncUser_TraeCommandsStopOnAnotherTargetsInstructions(t *testing.T) {
	home, source := userAgentTestHome(t)
	dir := filepath.Join(home, ".trae", "commands")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, trae]\n")
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Be terse.\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	instructions := filepath.Join(dir, "CLAUDE.md")
	original, err := os.ReadFile(instructions)
	if err != nil {
		t.Fatal(err)
	}
	personal := string(original) + "\nMy own line.\n"
	writeFile(t, instructions, personal)
	writeFile(t, filepath.Join(source, "commands", "CLAUDE.md"), "---\ndescription: Ship\n---\nGo.\n")

	if _, _, err := runUserAgentTest("--only", "trae"); err == nil || !strings.Contains(err.Error(), instructions) {
		t.Errorf("want a collision on %s, got %v", instructions, err)
	}
	if got, err := os.ReadFile(instructions); err != nil || string(got) != personal {
		t.Errorf("sync changed claude's instructions: %q, %v", got, err)
	}
}

func TestSyncUser_TraeCommandsStopAnotherTargetFromWritingTheirPath(t *testing.T) {
	home, source := userAgentTestHome(t)
	dir := filepath.Join(home, ".trae", "commands")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, trae]\n")
	writeFile(t, filepath.Join(source, "commands", "CLAUDE.md"), "---\ndescription: Ship\n---\nGo.\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(dir, "CLAUDE.md")
	original, err := os.ReadFile(command)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Be terse.\n")

	if _, _, err := runUserAgentTest("--only", "claude"); err == nil || !strings.Contains(err.Error(), command) {
		t.Errorf("want a collision on %s, got %v", command, err)
	}
	if got, err := os.ReadFile(command); err != nil || string(got) != string(original) {
		t.Errorf("sync changed trae's command: %q, %v", got, err)
	}
}

func TestSyncUser_TraeCommandNamedSkillUsesFileOwnership(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "commands", "SKILL.md"), "---\ndescription: A command\n---\nDo the work.\n")
	dir := filepath.Join(home, ".trae", "commands")
	mine := filepath.Join(dir, "mine.md")
	writeFile(t, mine, "My own command.\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Errorf("sync did not write the command: %v", err)
	}
	if got, err := os.ReadFile(mine); err != nil || string(got) != "My own command.\n" {
		t.Errorf("sync changed the existing command: %q, %v", got, err)
	}
}

func TestSyncUser_TraeCommandRemovalRefusesASymlink(t *testing.T) {
	home, source := userAgentTestHome(t)
	specPath := filepath.Join(source, "commands", "ship.md")
	writeFile(t, specPath, "---\ndescription: Ship\n---\nGo.\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(home, ".trae", "commands", "ship.md")
	personal := filepath.Join(home, "personal.md")
	if err := os.Rename(command, personal); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(personal, command); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}

	if _, _, err := runUserAgentTest("--only", "trae"); err == nil || !strings.Contains(err.Error(), "refusing to remove a command through a symlink") {
		t.Errorf("want an error about the symlink, got %v", err)
	}
	if _, err := os.Stat(personal); err != nil {
		t.Errorf("sync removed the symlink target: %v", err)
	}
	if _, err := os.Readlink(command); err != nil {
		t.Errorf("sync removed or replaced the symlink: %v", err)
	}
}

func TestSyncUser_TraeCommandsRejectEquivalentFilenames(t *testing.T) {
	for _, tc := range []struct{ first, second string }{
		{"Ship", "ship"},
		{"\U000003A3", "\U000003C2"},
		{"K", "\U0000212A"},
		{"caf\U000000E9", "cafe\U00000301"},
	} {
		t.Run(tc.first+"-"+tc.second, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			dir := filepath.Join(source, "commands")
			writeFile(t, filepath.Join(dir, "first.md"), "---\nname: "+tc.first+"\ndescription: First\n---\nOne.\n")
			writeFile(t, filepath.Join(dir, "second.md"), "---\nname: "+tc.second+"\ndescription: Second\n---\nTwo.\n")

			if _, _, err := runUserAgentTest("--only", "trae"); err == nil || !strings.Contains(err.Error(), "command filenames collide") {
				t.Errorf("want a filename collision, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(home, ".trae", "commands", tc.first+".md")); !os.IsNotExist(err) {
				t.Errorf("conflicting command was written: %v", err)
			}
		})
	}
}

func TestSyncUser_TraeCommandChecksWholeFileForEdits(t *testing.T) {
	home, source := userAgentTestHome(t)
	specPath := filepath.Join(source, "commands", "ship.md")
	writeFile(t, specPath, "---\ndescription: Ship\n---\nGo.\n"+userStart+"\nReference.\n"+userEnd+"\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(home, ".trae", "commands", "ship.md")
	original, err := os.ReadFile(command)
	if err != nil {
		t.Fatal(err)
	}
	personal := string(original) + "\nMy own line.\n"
	writeFile(t, command, personal)
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}

	if _, _, err := runUserAgentTest("--only", "trae"); err == nil {
		t.Error("sync removed a command that the user edited")
	}
	if got, err := os.ReadFile(command); err != nil || string(got) != personal {
		t.Errorf("sync changed the command: %q, %v", got, err)
	}
}

const userTraeCommand = "---\ndescription: Ship\nallowed-tools: [Read]\nargument-hint: <ref>\nmodel: opus\n---\nReview $ARGUMENTS\n"

func TestSyncUser_TraeCommandsNoteDroppedFieldsAndSyntax(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "commands", "ship.md"), userTraeCommand)
	_, warnings, err := runUserAgentTest("--only", "trae")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`allowed-tools` on 1 command has no effect on trae", "`argument-hint` on 1 command", "`model` on 1 command", "`$ARGUMENTS` on 1 command"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("want %q in:\n%s", want, warnings)
		}
	}
}

func TestSyncUser_TraeCommandsOnUnsupportedErrorFailsOnClaudeSyntax(t *testing.T) {
	home, source := userAgentTestHome(t)
	specPath := filepath.Join(source, "commands", "ship.md")
	writeFile(t, specPath, userTraeCommand)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "on-unsupported: error\n")
	_, _, err := runUserAgentTest("--only", "trae")
	if err == nil {
		t.Fatal("want sync --scope user to fail under on-unsupported: error")
	}
	for _, want := range []string{specPath + ":", "trae reads $ARGUMENTS in a command as plain text"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".trae", "commands", "ship.md")); !os.IsNotExist(err) {
		t.Errorf("a failed sync wrote the command: %v", err)
	}
}

func TestSyncUser_CommandsWarnForTargetsWithoutUserCommands(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship\n---\nGo.\n")
	writeFile(t, filepath.Join(source, "commands", "trae-only.md"), "---\ndescription: Trae\ntarget: trae\n---\nGo.\n")
	_, warnings, err := runUserAgentTest("--only", "claude,trae")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnings, "warning: claude: user-level commands are unsupported; skipping ship\n") {
		t.Errorf("want a claude warning naming only ship, got:\n%s", warnings)
	}
	if strings.Contains(warnings, "warning: trae: user-level commands") {
		t.Errorf("trae writes user commands, got:\n%s", warnings)
	}
}

func TestSyncUser_TraeCommandsSurviveOtherTargetAndGoWithTrae(t *testing.T) {
	home, source := userAgentTestHome(t)
	config := filepath.Join(source, "agnostic-ai.yaml")
	writeFile(t, config, "version: 1\ntargets: [claude, trae]\n")
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship\n---\nGo.\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".trae", "commands", "ship.md")
	statePath := filepath.Join(source, "state", "global.json")

	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("--only claude removed trae's command: %v", err)
	}
	state, err := loadUserState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Commands["trae"]; len(got) != 1 || got[0] != file {
		t.Errorf("--only claude lost trae's command record: %v", got)
	}

	writeFile(t, config, "version: 1\ntargets: [claude]\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("dropping trae kept %s: %v", file, err)
	}
	if state, err = loadUserState(statePath); err != nil {
		t.Fatal(err)
	}
	if _, ok := state.Commands["trae"]; ok {
		t.Errorf("dropping trae kept its command record: %v", state.Commands)
	}
}

func TestExplainUser_TraeCommandMatchesSync(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [trae, kiro]\n")
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship the change\n---\nGo.\n")
	path := filepath.Join(home, ".trae", "commands", "ship.md")
	out, err := runRoot(t, "explain", "--scope", "user", "commands/ship.md", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got explainOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("parse explain: %v\n%s", err, out)
	}
	if len(got.Contributions) != 1 || got.Contributions[0] != (contribution{Target: "trae", Path: filepath.ToSlash(path), Mode: "full"}) {
		t.Errorf("explain contributions = %+v, want trae %s", got.Contributions, path)
	}
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("sync did not write the path explain names: %v", err)
	}
}

func TestSyncUser_TraeCommandsKeepAnotherTargetsFileInTheCommandsFolder(t *testing.T) {
	home, source := userAgentTestHome(t)
	commands := filepath.Join(home, ".trae", "commands")
	t.Setenv("CLAUDE_CONFIG_DIR", commands)
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Be terse.\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	instructions := filepath.Join(commands, "CLAUDE.md")
	personal := readFile(t, instructions) + "\nMy own notes.\n"
	writeFile(t, instructions, personal)
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship\n---\nGo.\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(instructions); err != nil || string(got) != personal {
		t.Errorf("--only trae changed claude's %s: %q, %v", instructions, got, err)
	}
	state, err := loadUserState(filepath.Join(source, "state", "global.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(state.Files, instructions) {
		t.Errorf("--only trae dropped claude's record of %s: %v", instructions, state.Files)
	}
}

func TestSyncUser_CommandStateIsRefusedByThePreviousRelease(t *testing.T) {
	_, source := userAgentTestHome(t)
	path := filepath.Join(source, "state", "global.json")
	writeFile(t, path, `{"version":11,"files":[]}`)
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship\n---\nGo.\n")
	if _, warnings, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatalf("sync from a version 11 state: %v\n%s", err, warnings)
	}
	state, err := loadUserState(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Commands["trae"]) != 1 {
		t.Errorf("state lacks trae's command record: %+v", state.Commands)
	}
	if _, err := loadUserStateUpTo(path, 11); err == nil {
		t.Errorf("a release that reads state version 11 accepted this state file")
	}
}
