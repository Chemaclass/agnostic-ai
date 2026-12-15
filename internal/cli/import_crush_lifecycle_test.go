package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/crush"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportCrush_LifecycleHooksRoundTrip(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [crush]\nbuiltins: []\n")
	events := []string{
		"PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "PermissionResult",
		"SessionStart", "SessionEnd", "TurnStart", "TurnEnd", "StopFailure", "Interrupt", "PreCompact", "PostCompact",
	}
	hooks := map[string][]map[string]any{}
	for i, event := range events {
		hook := map[string]any{"name": "notify", "command": "echo " + event, "timeout": float64(1)}
		if i < 5 {
			hook["matcher"] = "^bash$"
		}
		hooks[event] = []map[string]any{hook}
	}
	body, err := json.Marshal(map[string]any{"hooks": hooks, "options": map[string]any{"debug": true}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "crush.json"), string(body))
	execCLI(t, "import", "crush")
	files, err := os.ReadDir(filepath.Join(dir, ".agnostic-ai", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(events) {
		t.Fatalf("imported %d hook files, want %d distinct events sharing a friendly name", len(files), len(events))
	}
	execCLI(t, "validate")
	execCLI(t, "sync", "--all")
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
	var got struct {
		Hooks   map[string][]map[string]any `json:"hooks"`
		Options map[string]any              `json:"options"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "crush.json"))), &got); err != nil {
		t.Fatal(err)
	}
	for _, entries := range got.Hooks {
		for _, entry := range entries {
			entry["command"] = adapters.StripHookTargetExport(entry["command"].(string), "crush")
		}
	}
	if !reflect.DeepEqual(got.Hooks, hooks) {
		t.Errorf("native lifecycle hooks changed: got %#v, want %#v", got.Hooks, hooks)
	}
	if got.Options["debug"] != true {
		t.Errorf("unrelated user settings changed: %v", got.Options)
	}
	first := readFile(t, filepath.Join(dir, "crush.json"))
	execCLI(t, "import", "crush")
	execCLI(t, "sync", "--all")
	if second := readFile(t, filepath.Join(dir, "crush.json")); second != first {
		t.Errorf("re-importing duplicate labels changed native hooks:\n%s", second)
	}
}

func TestValidate_AcceptsReleasedCrushLifecycleEvents(t *testing.T) {
	for _, event := range []string{
		"PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "PermissionResult",
		"SessionStart", "SessionEnd", "TurnStart", "TurnEnd", "StopFailure", "Interrupt", "PreCompact", "PostCompact",
		"session_start", "tUrN_eNd", "PRE_TOOL_USE",
	} {
		t.Run(event, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindHook, Path: "hooks/audit.yaml", Meta: map[string]any{"event": event, "command": "echo audit"}}
			if issues := lintHookEvents([]spec.Entry{entry}, []string{"crush"}); len(issues) != 0 {
				t.Errorf("released Crush event %s rejected: %v", event, issues)
			}
		})
	}
}

func TestImportCrush_AddingDuplicateLabelKeepsExistingIdentity(t *testing.T) {
	for _, first := range []string{"PreToolUse", "SessionStart"} {
		t.Run(first+" first", func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [crush]\nbuiltins: []\n")
			hooks := map[string][]map[string]any{}
			writeNative := func() {
				t.Helper()
				body, err := json.Marshal(map[string]any{"hooks": hooks})
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(dir, "crush.json"), string(body))
			}
			hooks[first] = []map[string]any{{"name": "audit", "command": "echo " + first}}
			writeNative()
			execCLI(t, "import", "crush")
			originalPath := filepath.Join(dir, ".agnostic-ai", "hooks", "audit.yaml")
			original := readFile(t, originalPath)
			second := "SessionStart"
			if first == second {
				second = "PreToolUse"
			}
			hooks[second] = []map[string]any{{"name": "audit", "command": "echo " + second}}
			writeNative()
			for range 2 {
				execCLI(t, "import", "crush")
				files, err := os.ReadDir(filepath.Join(dir, ".agnostic-ai", "hooks"))
				if err != nil {
					t.Fatal(err)
				}
				if len(files) != 2 {
					t.Errorf("adding a second label left stale hook specs: %v", files)
				}
				if got := readFile(t, originalPath); got != original {
					t.Errorf("existing matching identity changed:\n%s", got)
				}
				execCLI(t, "sync", "--all")
				execCLI(t, "sync", "--check")
				var got struct {
					Hooks map[string][]map[string]any `json:"hooks"`
				}
				if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "crush.json"))), &got); err != nil {
					t.Fatal(err)
				}
				for event := range hooks {
					entries := got.Hooks[event]
					if len(entries) != 1 || entries[0]["name"] != "audit" || adapters.StripHookTargetExport(entries[0]["command"].(string), "crush") != "echo "+event {
						t.Errorf("%s should run exactly once: %v", event, entries)
					}
				}
			}
		})
	}
}

func TestImportCrush_KeepsAnExistingHashedHookIdentity(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [crush]\nbuiltins: []\n")
	name := importer.HookSpecName("SessionStart", "", []string{"echo start"})
	path := filepath.Join(dir, ".agnostic-ai", "hooks", name+".yaml")
	raw, err := yaml.Marshal(map[string]any{
		"name": name, "event": "SessionStart", "command": "echo start", "target": "crush",
		"x-crush": map[string]any{"name": "audit"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(raw))
	writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"SessionStart":[{"name":"audit","command":"echo start"}]}}`)
	execCLI(t, "import", "crush")
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name() != name+".yaml" {
		t.Errorf("existing hashed identity was duplicated or renamed: %v", files)
	}
	execCLI(t, "sync", "--all")
	var got struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "crush.json"))), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Hooks["SessionStart"]) != 1 {
		t.Errorf("hashed hook runs more than once: %v", got.Hooks)
	}
}

func TestImportCrush_LocalLifecycleCommandsStayPersonal(t *testing.T) {
	for _, event := range crush.HookEvents() {
		t.Run(event, func(t *testing.T) {
			testutil.TempCwd(t)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [crush]\nbuiltins: []\n")
			shared := "name: shared\nevent: " + event + "\ncommand: echo shared\n"
			local := "name: personal\nevent: " + event + "\ncommand: [echo personal-one, echo personal-two]\n"
			writeFile(t, ".agnostic-ai/hooks/shared.yaml", shared)
			writeFile(t, filepath.Join(defaultProjectUser, "hooks/personal.yaml"), local)
			execCLI(t, "sync")
			before := readFile(t, "crush.json")
			execCLI(t, "import", "crush")
			files := sharedHookFiles(t)
			if len(files) != 1 || files["shared.yaml"] != shared {
				t.Errorf("personal commands copied into shared specs: %v", files)
			}
			if got := readFile(t, filepath.Join(defaultProjectUser, "hooks/personal.yaml")); got != local {
				t.Error("import changed personal spec")
			}
			execCLI(t, "sync")
			execCLI(t, "sync", "--check")
			if got := readFile(t, "crush.json"); got != before {
				t.Errorf("import duplicated native commands:\n%s", got)
			}
		})
	}
}

func TestImportCrush_SameCommandKeepsNativeIdentities(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hooks []crushNativeHook
	}{
		{"unnamed then named", []crushNativeHook{{Command: "echo start"}, {Name: "audit", Command: "echo start"}}},
		{"label equals generated filename", []crushNativeHook{{Command: "echo start"}, {Name: importer.HookSpecName("SessionStart", "", []string{"echo start"}), Command: "echo start"}}},
		{"spaced label different timeout", []crushNativeHook{{Name: " audit ", Command: "echo start", Timeout: 1}, {Name: " audit ", Command: "echo start", Timeout: 2}}},
		{"same label different timeout", []crushNativeHook{{Name: "audit", Command: "echo start", Timeout: 1}, {Name: "audit", Command: "echo start", Timeout: 2}}},
		{"unnamed different timeout", []crushNativeHook{{Command: "echo start", Timeout: 1}, {Command: "echo start", Timeout: 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [crush]\nbuiltins: []\n")
			body, err := json.Marshal(map[string]any{"hooks": map[string]any{"SessionStart": tc.hooks}})
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, "crush.json", string(body))
			dst := filepath.Join(dir, ".agnostic-ai/hooks")
			if err := os.MkdirAll(dst, 0o755); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			var summary strings.Builder
			out := defaultOutput()
			out.Out = &summary
			out.Verbosity = levelDefault
			for range 2 {
				summary.Reset()
				if err := runImportSource(newCLIImporter(out), dir, "crush", cfg); err != nil || !strings.Contains(summary.String(), "imported 2 hooks\n") {
					t.Fatalf("import = %q, %v", summary.String(), err)
				}
				files, err := os.ReadDir(dst)
				if err != nil {
					t.Fatal(err)
				}
				if len(files) != 2 {
					t.Fatalf("distinct native handlers overwrote a spec: %v", files)
				}
				execCLI(t, "sync")
				var got struct {
					Hooks map[string][]crushNativeHook `json:"hooks"`
				}
				if err := json.Unmarshal([]byte(readFile(t, "crush.json")), &got); err != nil {
					t.Fatal(err)
				}
				counts := map[crushNativeHook]int{}
				for _, hook := range got.Hooks["SessionStart"] {
					hook.Command = adapters.StripHookTargetExport(hook.Command, "crush")
					counts[hook]++
				}
				for _, hook := range tc.hooks {
					hook.Name = strings.TrimSpace(hook.Name)
					if counts[hook] != 1 {
						t.Errorf("native identity %+v should run once: %v", hook, counts)
					}
				}
			}
		})
	}
}

func TestImportCrush_CLIKeepsDistinctNativeHookIdentities(t *testing.T) {
	for _, layer := range []string{".agnostic-ai", defaultProjectUser} {
		for _, tc := range []struct {
			name string
			hook crushNativeHook
		}{
			{"different name", crushNativeHook{Name: "other", Timeout: 1}},
			{"different timeout", crushNativeHook{Name: "audit", Timeout: 2}},
			{"unnamed", crushNativeHook{Timeout: 1}},
			{"default timeout", crushNativeHook{Name: "audit"}},
		} {
			t.Run(layer+"/"+tc.name, func(t *testing.T) {
				testutil.TempCwd(t)
				silence(t)
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [crush]\nbuiltins: []\n")
				existing := "name: existing\non: before-tool\nmatch: shell\ncommand: echo audit\ntimeout: 1\nx-crush:\n  name: audit\n"
				path := filepath.Join(layer, "hooks", "existing.yaml")
				writeFile(t, path, existing)
				hook := tc.hook
				hook.Matcher, hook.Command = "^bash$", "echo audit"
				body, err := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": []crushNativeHook{hook}}})
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, "crush.json", string(body))

				execCLI(t, "import", "crush")
				files := sharedHookFiles(t)
				want := 1
				if layer == ".agnostic-ai" {
					want++
				}
				if len(files) != want {
					t.Fatalf("distinct native handler was discarded: got %v, want %d shared specs", files, want)
				}
				for name, raw := range files {
					if name != "existing.yaml" && !matchesCrushFixtureHook(raw, "PreToolUse", hook) {
						t.Errorf("imported spec %s lost native identity %+v", name, hook)
					}
				}
				if got := readFile(t, path); got != existing {
					t.Errorf("import changed existing spec:\n%s", got)
				}
				execCLI(t, "import", "crush")
				if got := sharedHookFiles(t); !reflect.DeepEqual(got, files) {
					t.Errorf("unchanged re-import changed shared specs: got %v, want %v", got, files)
				}
			})
		}
	}
}

func TestImportCrush_PersonalNameCollisionKeepsDistinctTimeout(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [crush]\nbuiltins: []\n")
	personal := "name: audit\non: before-tool\nmatch: shell\ncommand: echo audit\ntimeout: 1\n"
	personalPath := filepath.Join(defaultProjectUser, "hooks", "audit.yaml")
	writeFile(t, personalPath, personal)
	hook := crushNativeHook{Name: "audit", Matcher: "^bash$", Command: "echo audit", Timeout: 2}
	body, err := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": []crushNativeHook{hook}}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "crush.json", string(body))
	execCLI(t, "import", "crush")
	files := sharedHookFiles(t)
	if len(files) != 1 {
		t.Fatalf("distinct native timeout was discarded: %v", files)
	}
	for name, raw := range files {
		if name == "audit.yaml" {
			t.Error("import reused the personal spec name")
		}
		if !matchesCrushFixtureHook(raw, "PreToolUse", hook) {
			t.Errorf("imported spec %s lost native identity %+v", name, hook)
		}
	}
	execCLI(t, "import", "crush")
	if got := sharedHookFiles(t); !reflect.DeepEqual(got, files) {
		t.Errorf("unchanged re-import changed shared specs: got %v, want %v", got, files)
	}
	if got := readFile(t, personalPath); got != personal {
		t.Errorf("import changed personal spec:\n%s", got)
	}
	execCLI(t, "sync")
	execCLI(t, "sync", "--check")
	var got struct {
		Hooks map[string][]crushNativeHook `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "crush.json")), &got); err != nil {
		t.Fatal(err)
	}
	counts := map[int]int{}
	for _, entry := range got.Hooks["PreToolUse"] {
		if entry.Name != "audit" || entry.Matcher != hook.Matcher || adapters.StripHookTargetExport(entry.Command, "crush") != hook.Command {
			t.Errorf("sync changed native identity: %+v", entry)
		}
		counts[entry.Timeout]++
	}
	if !reflect.DeepEqual(counts, map[int]int{1: 1, 2: 1}) {
		t.Errorf("each timeout should run once: %v", counts)
	}
}

type crushNativeHook struct {
	Name    string `json:"name"`
	Matcher string `json:"matcher"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

func matchesCrushFixtureHook(raw, event string, want crushNativeHook) bool {
	entry, err := spec.ParseYAMLBytes(spec.KindHook, []byte(raw))
	if err != nil || !entry.EmitsTo("crush") {
		return false
	}
	native, reason := entry.NativeHook("crush")
	if reason != "" {
		return false
	}
	body, err := crush.HookDoc(adapters.TargetHook("crush", native), adapters.DiscardNotes)
	if err != nil {
		return false
	}
	var doc struct {
		Hooks map[string][]crushNativeHook `json:"hooks"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return false
	}
	want.Name = strings.TrimSpace(want.Name)
	for _, got := range doc.Hooks[event] {
		got.Command = adapters.StripHookTargetExport(got.Command, "crush")
		if got == want {
			return true
		}
	}
	return false
}

func TestImportCrush_UnchangedCommandPathKeepsNativeIdentities(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [crush]\nbuiltins: []\n")
	writeFile(t, "crush.json", `{"hooks":{"PreToolUse":[{"name":"audit","matcher":"^bash$","command":"cat .claude/hooks/policy.json","timeout":1},{"name":"audit","matcher":"^bash$","command":"cat .claude/hooks/policy.json","timeout":2}]}}`)
	execCLI(t, "import", "crush")
	files := sharedHookFiles(t)
	if len(files) != 2 {
		t.Fatalf("distinct native timeouts overwrote a spec: %v", files)
	}
	counts := map[int]int{}
	for name, raw := range files {
		entry, err := spec.ParseYAMLBytes(spec.KindHook, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if entry.Meta["command"] != "cat .claude/hooks/policy.json" {
			t.Errorf("%s lost the declared command: %v", name, entry.Meta["command"])
		}
		native, ok := entry.Meta["x-crush"].(map[string]any)
		if !ok || native["name"] != "audit" {
			t.Errorf("%s lost native name: %v", name, native)
		}
		timeout, ok := entry.Meta["timeout"].(int)
		if !ok {
			t.Errorf("%s lost timeout: %v", name, entry.Meta["timeout"])
		}
		counts[timeout]++
	}
	if !reflect.DeepEqual(counts, map[int]int{1: 1, 2: 1}) {
		t.Errorf("each timeout should import once: %v", counts)
	}
	execCLI(t, "import", "crush")
	if got := sharedHookFiles(t); !reflect.DeepEqual(got, files) {
		t.Errorf("unchanged re-import changed shared specs: got %v, want %v", got, files)
	}
}
