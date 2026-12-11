package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

const openhandsUserHookSpec = "name: review\nevent: SessionStart\ntarget: openhands\ncommand: printf fixture\n"

func TestSyncUser_OpenhandsSDKPreservesExistingHookLayouts(t *testing.T) {
	for _, tc := range []struct{ name, original, event string }{
		{"flat snake case", "{\n  \"session_start\": [ {\"matcher\":\"*\", \"hooks\":[{\"command\":\"printf mine\"}]} ],\n  \"stop\": [ ]\n}\n", "session_start"},
		{"wrapped Pascal case", "{\n  \"hooks\": {\n    \"SessionStart\": [ {\"matcher\":\"*\", \"hooks\":[{\"command\":\"printf mine\"}]} ]\n  },\n  \"user_note\": \"leave the surrounding bytes\"\n}\n", "SessionStart"},
		{"wrapped snake case", "{\n \"hooks\": { \"session_start\": [{\"hooks\":[{\"command\":\"printf mine\"}]}] }\n}\n", "session_start"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			t.Setenv("OH_PERSISTENCE_DIR", "")
			file := filepath.Join(home, ".openhands", "hooks.json")
			writeFile(t, file, tc.original)
			if err := os.Chmod(file, 0o600); err != nil {
				t.Fatal(err)
			}
			specPath := filepath.Join(source, "hooks", "review.yaml")
			writeFile(t, specPath, openhandsUserHookSpec)
			run := func() {
				t.Helper()
				if out, warnings, err := runUserAgentTest("--only", "openhands"); err != nil {
					t.Fatalf("sync: %v\n%s%s", err, out, warnings)
				}
			}
			run()
			out := readFile(t, file)
			if strings.Count(out, `"`+tc.event+`"`) != 1 || strings.Count(out, "printf fixture") != 1 || !strings.Contains(out, "printf mine") {
				t.Errorf("unexpected managed hooks: %s", out)
			}
			if info, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Errorf("private user hook file after sync: %v, %v", info, err)
			}
			if _, _, err := runUserAgentTest("--only", "openhands", "--check"); err != nil {
				t.Errorf("second sync reports drift: %v", err)
			}
			if err := os.Remove(specPath); err != nil {
				t.Fatal(err)
			}
			run()
			if got := readFile(t, file); got != tc.original {
				t.Errorf("removing the spec did not restore the original bytes:\n%s", got)
			}
		})
	}
}

func TestSyncUser_OpenhandsSDKCreatesAndRemovesAPrivateHookFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := t.TempDir()
	t.Setenv("OH_PERSISTENCE_DIR", root)
	t.Setenv("OPENHANDS_PERSISTENCE_DIR", filepath.Join(home, "retired"))
	specPath := filepath.Join(source, "hooks", "review.yaml")
	writeFile(t, specPath, openhandsUserHookSpec)
	path := filepath.Join(root, "hooks.json")
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.Contains(got, `"session_start"`) || strings.Contains(got, `"SessionStart"`) {
		t.Errorf("new file should use native event keys: %s", got)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("created hook must be private: %v, %v", info, err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands", "--check"); err != nil {
		t.Errorf("second sync reports drift: %v", err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("removal left a file sync created: %v", err)
	}
}

func TestSyncUser_OpenhandsSDKKeepsOwnershipAtTheRecordedRoot(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv("OH_PERSISTENCE_DIR", "")
	previous := filepath.Join(home, ".openhands", "hooks.json")
	const original = "{\n  \"stop\": [ {\"hooks\":[{\"command\":\"printf mine\"}]} ]\n}\n"
	writeFile(t, previous, original)
	specPath := filepath.Join(source, "hooks", "review.yaml")
	writeFile(t, specPath, openhandsUserHookSpec)
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	native := readFile(t, previous)
	root := filepath.Join(home, "sdk")
	t.Setenv("OH_PERSISTENCE_DIR", root)
	file := filepath.Join(root, "hooks.json")
	writeFile(t, file, native)
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, previous); got != original {
		t.Errorf("moving roots did not restore the old file: %s", got)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, file); got != native {
		t.Errorf("the equal entry in another root was not ours: %s", got)
	}
}

func TestSyncUser_OpenhandsSDKReleasesAnExistingOutsideHookFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := config.ResolveSourceExisting(t.TempDir())
	t.Setenv("OH_PERSISTENCE_DIR", root)
	path := filepath.Join(root, "hooks.json")
	const original = "{\n  \"stop\": [ {\"hooks\":[{\"command\":\"printf mine\"}]} ]\n}\n"
	writeFile(t, path, original)
	specPath := filepath.Join(source, "hooks", "review.yaml")
	writeFile(t, specPath, openhandsUserHookSpec)
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands", "--check"); err != nil {
		t.Errorf("second sync reports drift: %v", err)
	}
	t.Setenv("OH_PERSISTENCE_DIR", filepath.Join(home, "next"))
	if _, _, err := runUserAgentTest("--only", "openhands"); err == nil || !strings.Contains(err.Error(), "OH_PERSISTENCE_DIR") || !strings.Contains(err.Error(), path) {
		t.Errorf("expected refusal to edit a previous outside root, got %v", err)
	}
	if got := readFile(t, path); !strings.Contains(got, "printf fixture") {
		t.Error("refusal changed the old hooks")
	}
	t.Setenv("OH_PERSISTENCE_DIR", root)
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("removing the spec did not restore the existing file: %s", got)
	}
	t.Setenv("OH_PERSISTENCE_DIR", filepath.Join(home, "next"))
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Errorf("released user file still prevents switching roots: %v", err)
	}
}

func TestSyncUser_ExcludedOpenhandsKeepsOutsideHooksWithoutItsEnvironment(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := config.ResolveSourceExisting(t.TempDir())
	t.Setenv("OH_PERSISTENCE_DIR", root)
	specPath := filepath.Join(source, "hooks", "review.yaml")
	writeFile(t, specPath, strings.Replace(openhandsUserHookSpec, "printf fixture", ".agnostic-ai/scripts/review.sh", 1))
	const script = "#!/bin/sh\necho checked\n"
	scriptPath := filepath.Join(source, "scripts", "review.sh")
	writeFile(t, scriptPath, script)
	if err := os.Chmod(scriptPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(root, "hooks.json")
	copied := filepath.Join(root, "hooks", "review.sh")
	before := readFile(t, hooks)

	t.Setenv("OH_PERSISTENCE_DIR", "")
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Use plain words.\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(home, ".claude", "CLAUDE.md")); !strings.Contains(got, "Use plain words.") {
		t.Errorf("missing Claude instructions: %s", got)
	}
	if _, _, err := runUserAgentTest("--only", "claude", "--check"); err != nil {
		t.Errorf("checking the selected tool failed: %v", err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands"); err == nil || !strings.Contains(err.Error(), "OH_PERSISTENCE_DIR") || !strings.Contains(err.Error(), hooks) {
		t.Errorf("expected the recorded OpenHands path and variable, got %v", err)
	}
	if readFile(t, hooks) != before || readFile(t, copied) != script {
		t.Error("sync changed the unselected OpenHands hooks")
	}

	t.Setenv("OH_PERSISTENCE_DIR", root)
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{hooks, copied} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("restoring the root did not release %s: %v", path, err)
		}
	}
}

func TestSyncUser_OpenhandsSDKKeepsOwnershipAcrossRootAlias(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := filepath.Join(home, "sdk")
	t.Setenv("OH_PERSISTENCE_DIR", root)
	specPath := filepath.Join(source, "hooks", "review.yaml")
	writeFile(t, specPath, openhandsUserHookSpec)
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "hooks.json")
	original := readFile(t, path)
	alias := filepath.Join(home, "linked-sdk")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	t.Setenv("OH_PERSISTENCE_DIR", alias)
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("the root alias changed managed hooks: %s", got)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the root alias lost ownership of the hook file: %v", err)
	}
}

func TestSyncUser_OpenhandsSDKSkipsUnknownHookEventWithANote(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv("OH_PERSISTENCE_DIR", "")
	writeFile(t, filepath.Join(source, "hooks", "review.yaml"), openhandsUserHookSpec)
	writeFile(t, filepath.Join(source, "hooks", "notify.yaml"), "name: notify\ntarget: openhands\nevent: Notification\ncommand: .agnostic-ai/scripts/missing.sh\n")
	out, warnings, err := runUserAgentTest("--only", "openhands")
	if err != nil {
		t.Fatalf("sync: %v\n%s%s", err, out, warnings)
	}
	got := readFile(t, filepath.Join(home, ".openhands", "hooks.json"))
	if !strings.Contains(got, "printf fixture") || strings.Contains(got, "missing.sh") {
		t.Errorf("want the valid hook written and the unknown event skipped: %s", got)
	}
	if text := out + warnings; !strings.Contains(text, `"Notification"`) {
		t.Errorf("missing note naming the skipped event:\n%s", text)
	}
}
