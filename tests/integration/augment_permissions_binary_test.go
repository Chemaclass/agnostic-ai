package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAugmentPermissions_BuiltBinaryKeepsTheOrderedProjectPolicy(t *testing.T) {
	binary := builtBinary(t)
	for _, tc := range []struct {
		name     string
		policy   string
		portable bool
		settings map[string]string
		fragment string
	}{
		{"legacy shell matcher", `[
			{"toolName":"terminal","shellInputRegex":"^fixture-marker$","permission":{"type":"deny"}},
			{"toolName":"terminal","permission":{"type":"ask-user"}},
			{"toolName":"read","permission":{"type":"deny"}}
		]`, false, nil, ""},
		{"current shell name and rule fields", `[
			{"toolName":"bash","permission":{"type":"deny"}},
			{"toolName":"read","permission":{"type":"deny"}},
			{"toolName":"web-fetch","permission":{"type":"ask-user"},"eventType":"tool-response"}
		]`, false, nil, ""},
		{"repeated tool", `[
			{"toolName":"read","permission":{"type":"deny"}},
			{"toolName":"read","permission":{"type":"ask-user"}}
		]`, false, nil, ""},
		{"native order", `[
			{"toolName":"read","permission":{"type":"ask-user"}},
			{"toolName":"write","permission":{"type":"deny"}}
		]`, false, nil, ""},
		{"also supplied by portable settings", `[
			{"toolName":"bash","permission":{"type":"deny"}},
			{"toolName":"read","permission":{"type":"deny"}}
		]`, false, map[string]string{"team.yaml": "permissions:\n  deny: [read]\n"}, "bash"},
		{"authored native layers and translated tail", `[
			{"toolName":"read","permission":{"type":"deny"}},
			{"toolName":"bash","permission":{"type":"deny"}},
			{"toolName":"web-fetch","permission":{"type":"deny"}},
			{"toolName":"write","permission":{"type":"deny"}}
		]`, false, map[string]string{
			"base/policy.yaml": "x-augment:\n  toolPermissions:\n    - toolName: read\n      permission: {type: deny}\n",
			"team.yaml":        "x-augment:\n  toolPermissions:\n    - toolName: web-fetch\n      permission: {type: deny}\npermissions:\n  deny: [write]\n",
		}, "bash"},
		{"preceding portable write rule", `[
			{"toolName":"read","permission":{"type":"deny"}},
			{"toolName":"write","permission":{"type":"deny"}}
		]`, false, map[string]string{"base.yaml": "permissions:\n  deny: [write]\n"}, "read"},
		{"matching portable layer", `[
			{"toolName":"read","permission":{"type":"deny"}},
			{"toolName":"write","permission":{"type":"deny"}}
		]`, true, map[string]string{"base.yaml": "permissions:\n  deny: [read]\n"}, "write"},
		{"portable order", `[
			{"toolName":"write","permission":{"type":"deny"}},
			{"toolName":"read","permission":{"type":"ask-user"}},
			{"toolName":"web-search","permission":{"type":"allow"}}
		]`, true, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const nativePath = ".augment/settings.json"
			const specPath = ".agnostic-ai/settings/permissions-augment.yaml"
			var want []any
			if err := json.Unmarshal([]byte(tc.policy), &want); err != nil {
				t.Fatal(err)
			}
			dir, home := t.TempDir(), t.TempDir()
			writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\nbuiltins: []\n")
			writeProjectFile(t, dir, nativePath, `{"theme":"ansi","toolPermissions":`+tc.policy+`}`)
			for path, content := range tc.settings {
				writeProjectFile(t, dir, ".agnostic-ai/settings/"+path, content)
			}
			run := func(args ...string) {
				t.Helper()
				if out, err := runAugmentPermissionCommand(binary, dir, home, args...); err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
			}
			for attempt := 1; attempt <= 2; attempt++ {
				run("import", "augment")
				run("sync")
				run("sync", "--check")
				var got struct {
					Theme           string `json:"theme"`
					ToolPermissions []any  `json:"toolPermissions"`
				}
				if err := json.Unmarshal([]byte(readProjectFile(t, dir, nativePath)), &got); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got.ToolPermissions, want) {
					t.Errorf("toolPermissions after sync %d = %v, want %v", attempt, got.ToolPermissions, want)
				}
				if got.Theme != "ansi" {
					t.Errorf("theme after sync %d = %q, want ansi", attempt, got.Theme)
				}
			}
			run("lint")
			spec := readProjectFile(t, dir, specPath)
			importedPortable := strings.Contains(spec, "permissions:\n")
			importedNative := strings.Contains(spec, "x-augment:\n    toolPermissions:\n")
			if importedPortable != tc.portable || importedNative == tc.portable {
				t.Errorf("expected imported policy projection portable=%v, got:\n%s", tc.portable, spec)
			}
			if tc.fragment != "" {
				key, value := "toolName:", "toolName: "+tc.fragment
				if tc.portable {
					key, value = "\n        - ", "\n        - "+tc.fragment+"\n"
				}
				if strings.Count(spec, key) != 1 || !strings.Contains(spec, value) {
					t.Errorf("the imported spec should only own the %s rule:\n%s", tc.fragment, spec)
				}
			}
			for path, content := range tc.settings {
				if got := readProjectFile(t, dir, ".agnostic-ai/settings/"+path); got != content {
					t.Errorf("authored settings changed at %s", path)
				}
			}
		})
	}
}

func TestAugmentPermissions_BuiltBinaryKeepsIndependentRulesPortable(t *testing.T) {
	binary := builtBinary(t)
	dir, home := t.TempDir(), t.TempDir()
	const nativePath = ".augment/settings.json"
	const policy = `[
		{"toolName":"write","permission":{"type":"deny"}},
		{"toolName":"terminal","shellInputRegex":"^fixture-marker$","permission":{"type":"deny"}},
		{"toolName":"terminal","permission":{"type":"ask-user"}},
		{"toolName":"read","permission":{"type":"allow"}}
	]`
	writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\nbuiltins: []\n")
	writeProjectFile(t, dir, nativePath, `{"toolPermissions":`+policy+`}`)
	if out, err := runAugmentPermissionCommand(binary, dir, home, "import", "augment"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	want := map[string][]string{"deny": {"write"}, "allow": {"read"}}
	if got := readPermissionsSpecs(t, filepath.Join(dir, ".agnostic-ai", "settings")); !reflect.DeepEqual(got, want) {
		t.Errorf("portable permissions = %v, want %v", got, want)
	}
	source := readProjectFile(t, dir, ".agnostic-ai/settings/permissions-augment.yaml")
	if strings.Count(source, "toolName:") != 3 || !strings.Contains(source, "shellInputRegex: ^fixture-marker$") {
		t.Errorf("expected only the native prefix:\n%s", source)
	}
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(nativePath))); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"sync"}, {"sync", "--check"}} {
		if out, err := runAugmentPermissionCommand(binary, dir, home, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	var rebuilt struct {
		ToolPermissions []any `json:"toolPermissions"`
	}
	if err := json.Unmarshal([]byte(readProjectFile(t, dir, nativePath)), &rebuilt); err != nil {
		t.Fatal(err)
	}
	var expected []any
	if err := json.Unmarshal([]byte(policy), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt.ToolPermissions, expected) {
		t.Errorf("rebuilt policy = %v, want %v", rebuilt.ToolPermissions, expected)
	}
}

func TestAugmentPermissions_BuiltBinaryStopsBeforeAdoptingConflictingRules(t *testing.T) {
	binary := builtBinary(t)
	for _, tc := range []struct {
		name, native, settings string
	}{
		{
			name: "native", native: `{"toolPermissions":[{"toolName":"bash","permission":{"type":"deny"}}]}`,
			settings: "x-augment:\n  toolPermissions:\n    - toolName: read\n      permission: {type: deny}\n",
		},
		{
			name: "portable", native: `{"toolPermissions":[{"toolName":"read","permission":{"type":"deny"}}]}`,
			settings: "permissions:\n  deny: [write]\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, home := t.TempDir(), t.TempDir()
			const nativePath = ".augment/settings.json"
			const settingsPath = ".agnostic-ai/settings/base.yaml"
			writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\nbuiltins: []\n")
			writeProjectFile(t, dir, nativePath, tc.native)
			writeProjectFile(t, dir, settingsPath, tc.settings)
			writeProjectFile(t, dir, ".augment/agents/fixture.md", "---\nname: fixture\ndescription: Fixture agent\n---\nReview a fixture.\n")

			out, err := runAugmentPermissionCommand(binary, dir, home, "import", "augment")
			if err == nil || !strings.Contains(out, "stored toolPermissions conflict") {
				t.Errorf("import returned %v, want the policy conflict:\n%s", err, out)
			}
			for _, path := range []string{".agnostic-ai/settings/permissions-augment.yaml", ".agnostic-ai/agents/fixture.md"} {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); !os.IsNotExist(err) {
					t.Errorf("failed import left %s: %v", path, err)
				}
			}
			if got := readProjectFile(t, dir, nativePath); got != tc.native {
				t.Error("failed import changed the native settings")
			}
			if got := readProjectFile(t, dir, settingsPath); got != tc.settings {
				t.Error("failed import changed the authored settings")
			}
		})
	}
}

func runAugmentPermissionCommand(binary, dir, home string, args ...string) (string, error) {
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "AGNOSTIC_AI_HOME="+filepath.Join(home, "source"), "AGNOSTIC_AI_TARGET=", "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}
