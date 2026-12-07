package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const guardSpec = "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: '$CLAUDE_PROJECT_DIR/.agnostic-ai/scripts/guard.sh'\nfailClosed: true\n"

func TestSyncUser_FactoryHooksFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	file := filepath.Join(home, ".factory", "hooks.json")
	writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
	specPath := filepath.Join(source, "hooks", "guard.yaml")
	writeFile(t, specPath, guardSpec)
	if _, _, err := runUserAgentTest("--only", "factory"); err != nil {
		t.Fatal(err)
	}
	doc := readUserJSON(t, file)
	if _, wrapped := doc["hooks"]; wrapped {
		t.Fatalf("Factory's file has no hooks key: %v", doc)
	}
	groups, _ := doc["PreToolUse"].([]any)
	if len(groups) != 1 {
		t.Fatalf("PreToolUse groups: %v", doc)
	}
	group := groups[0].(map[string]any)
	handler := group["hooks"].([]any)[0].(map[string]any)
	script := filepath.Join(home, ".factory", "hooks", "guard.sh")
	if group["matcher"] != "Bash" || handler["onFailure"] != "block" || handler["type"] != "command" {
		t.Errorf("group = %v", group)
	}
	// A temp dir such as RUNNER~1 on Windows makes sync shell-quote the directory.
	if command, _ := handler["command"].(string); !strings.Contains(strings.ReplaceAll(command, "'", ""), filepath.ToSlash(script)) {
		t.Errorf("command %q does not run %s", command, script)
	}
	if _, err := os.Stat(script); err != nil {
		t.Errorf("script not copied: %v", err)
	}
	if _, _, err := runUserAgentTest("--only", "factory", "--check"); err != nil {
		t.Errorf("second run reports a change: %v", err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "factory"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("removed spec left %s: %v", file, err)
	}
}

func TestSyncUser_FactoryHooksKeepHandWrittenEntries(t *testing.T) {
	home, source := userAgentTestHome(t)
	file := filepath.Join(home, ".factory", "hooks.json")
	original := "{\n    \"Stop\": [ {\"matcher\":\"\", \"hooks\":[{\"type\":\"command\",\"command\":\"echo mine\"}]} ],\n    \"PreToolUse\": [\n        {\"matcher\": \"Edit\", \"hooks\": [{\"type\": \"command\", \"command\": \"echo mine\", \"timeout\": 5}]}\n    ]\n}\n"
	writeFile(t, file, original)
	specPath := filepath.Join(source, "hooks", "guard.yaml")
	writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
	writeFile(t, specPath, guardSpec)
	if _, _, err := runUserAgentTest("--only", "factory"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), "    \"Stop\": [ {\"matcher\":\"\", \"hooks\":[{\"type\":\"command\",\"command\":\"echo mine\"}]} ],\n") ||
		!strings.Contains(string(data), "        {\"matcher\": \"Edit\", \"hooks\": [{\"type\": \"command\", \"command\": \"echo mine\", \"timeout\": 5}]}") {
		t.Errorf("hand-written entries changed:\n%s", data)
	}
	if groups := readUserJSON(t, file)["PreToolUse"].([]any); len(groups) != 2 {
		t.Errorf("PreToolUse groups: %v", groups)
	}
	if _, _, err := runUserAgentTest("--only", "factory", "--check"); err != nil {
		t.Errorf("second run reports a change: %v", err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "factory"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) != original {
		t.Errorf("removal did not restore the file:\n%s", data)
	}
}

func TestSyncUser_TraeHooksFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	file := filepath.Join(home, ".trae", "hooks.json")
	original := "{\n  \"version\": 1,\n  \"hooks\": {\n    \"Stop\": [{\"matcher\": \"\", \"hooks\": [{\"type\": \"command\", \"command\": \"echo mine\"}]}]\n  }\n}\n"
	writeFile(t, file, original)
	writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
	specPath := filepath.Join(source, "hooks", "guard.yaml")
	writeFile(t, specPath, "name: guard\nevent: PreToolUse\nmatcher: RunCommand\ncommand: '$CLAUDE_PROJECT_DIR/.agnostic-ai/scripts/guard.sh'\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	doc := readUserJSON(t, file)
	hooks, _ := doc["hooks"].(map[string]any)
	if doc["version"] != float64(1) || len(hooks["PreToolUse"].([]any)) != 1 || len(hooks["Stop"].([]any)) != 1 {
		t.Fatalf("doc = %v", doc)
	}
	handler := hooks["PreToolUse"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	script := filepath.Join(home, ".trae", "hooks", "guard.sh")
	if command, _ := handler["command"].(string); !strings.Contains(strings.ReplaceAll(command, "'", ""), filepath.ToSlash(script)) {
		t.Errorf("command %q does not run %s", command, script)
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
	if data, _ := os.ReadFile(file); string(data) != original {
		t.Errorf("removal did not restore the file:\n%s", data)
	}
}

func TestSyncUser_TraeHooksCreateAndRemoveFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	file := filepath.Join(home, ".trae", "hooks.json")
	specPath := filepath.Join(source, "hooks", "start.yaml")
	writeFile(t, specPath, "name: start\nevent: SessionStart\ncommand: echo hi\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if doc := readUserJSON(t, file); doc["version"] != float64(1) {
		t.Errorf("doc = %v", doc)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("removed spec left %s: %v", file, err)
	}
}

func TestSyncUser_FactoryHooksKeepEmptyListText(t *testing.T) {
	for name, original := range map[string]string{
		"spaces":     "{\n  \"PreToolUse\": [ ],\n  \"Stop\": [{\"matcher\": \"\", \"hooks\": [{\"type\": \"command\", \"command\": \"echo mine\"}]}]\n}\n",
		"line break": "{\n  \"PreToolUse\": [\n  ],\n  \"Stop\": [{\"matcher\": \"\", \"hooks\": [{\"type\": \"command\", \"command\": \"echo mine\"}]}]\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			file := filepath.Join(home, ".factory", "hooks.json")
			writeFile(t, file, original)
			specPath := filepath.Join(source, "hooks", "guard.yaml")
			writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
			writeFile(t, specPath, guardSpec)
			if _, _, err := runUserAgentTest("--only", "factory"); err != nil {
				t.Fatal(err)
			}
			if groups, _ := readUserJSON(t, file)["PreToolUse"].([]any); len(groups) != 1 {
				t.Fatalf("PreToolUse groups: %v", groups)
			}
			if err := os.Remove(specPath); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runUserAgentTest("--only", "factory"); err != nil {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(file); string(data) != original {
				t.Errorf("removal did not restore the file:\n%s", data)
			}
		})
	}
}

func TestSyncUser_TraeHooksRefuseAnotherVersion(t *testing.T) {
	home, source := userAgentTestHome(t)
	file := filepath.Join(home, ".trae", "hooks.json")
	original := "{\n  \"version\": 2,\n  \"hooks\": {}\n}\n"
	writeFile(t, file, original)
	writeFile(t, filepath.Join(source, "hooks", "start.yaml"), "name: start\nevent: SessionStart\ncommand: echo hi\n")
	_, warnings, err := runUserAgentTest("--only", "trae")
	if err == nil || !strings.Contains(err.Error()+warnings, "version 1") {
		t.Errorf("want a version error, got %v\n%s", err, warnings)
	}
	if data, _ := os.ReadFile(file); string(data) != original {
		t.Errorf("file changed:\n%s", data)
	}
}

func TestSyncUser_TraeHooksAnotherVersionUnreadWithNothingToWrite(t *testing.T) {
	home, _ := userAgentTestHome(t)
	file := filepath.Join(home, ".trae", "hooks.json")
	original := "{\n  \"version\": 2,\n  \"hooks\": {}\n}\n"
	writeFile(t, file, original)
	if _, warnings, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if data, _ := os.ReadFile(file); string(data) != original {
		t.Errorf("file changed:\n%s", data)
	}
}

func TestSyncUser_HooksFileUnreadWithNothingToWrite(t *testing.T) {
	for _, target := range []string{"factory", "trae", "cursor"} {
		for _, body := range []string{"", "[]", "null"} {
			t.Run(target+"/"+body, func(t *testing.T) {
				home, _ := userAgentTestHome(t)
				file := filepath.Join(home, "."+target, "hooks.json")
				writeFile(t, file, body)
				if _, warnings, err := runUserAgentTest("--only", target); err != nil {
					t.Fatalf("sync: %v\n%s", err, warnings)
				}
				if data, _ := os.ReadFile(file); string(data) != body {
					t.Errorf("file changed:\n%s", data)
				}
			})
		}
	}
}

func TestSyncUser_HooksFileNullIsAParseError(t *testing.T) {
	for target, spec := range map[string]string{"factory": guardSpec, "trae": "name: start\nevent: SessionStart\ncommand: echo hi\n", "cursor": "name: start\nevent: sessionStart\ncommand: echo hi\n"} {
		t.Run(target, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			file := filepath.Join(home, "."+target, "hooks.json")
			writeFile(t, file, "null")
			writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
			writeFile(t, filepath.Join(source, "hooks", "start.yaml"), spec)
			_, warnings, err := runUserAgentTest("--only", target)
			if err == nil || !strings.Contains(err.Error(), file) {
				t.Errorf("want a parse error naming %s, got %v\n%s", file, err, warnings)
			}
			if data, _ := os.ReadFile(file); string(data) != "null" {
				t.Errorf("file changed:\n%s", data)
			}
		})
	}
}

func TestSyncUser_HooksRefuseNonListEventAndNonObjectHooks(t *testing.T) {
	for name, tc := range map[string]struct{ target, original, spec string }{
		"factory event": {"factory", "{\"PreToolUse\": {\"note\": \"not a list\"}}\n", guardSpec},
		"trae hooks":    {"trae", "{\"version\": 1, \"hooks\": []}\n", "name: start\nevent: SessionStart\ncommand: echo hi\n"},
		"trae event":    {"trae", "{\"version\": 1, \"hooks\": {\"SessionStart\": \"mine\"}}\n", "name: start\nevent: SessionStart\ncommand: echo hi\n"},
	} {
		t.Run(name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			file := filepath.Join(home, "."+tc.target, "hooks.json")
			writeFile(t, file, tc.original)
			writeFile(t, filepath.Join(source, "scripts", "guard.sh"), "#!/bin/sh\nexit 0\n")
			writeFile(t, filepath.Join(source, "hooks", "start.yaml"), tc.spec)
			_, warnings, err := runUserAgentTest("--only", tc.target)
			if err == nil || !strings.Contains(err.Error(), file) {
				t.Errorf("want an error naming %s, got %v\n%s", file, err, warnings)
			}
			if data, _ := os.ReadFile(file); string(data) != tc.original {
				t.Errorf("file changed:\n%s", data)
			}
		})
	}
}
