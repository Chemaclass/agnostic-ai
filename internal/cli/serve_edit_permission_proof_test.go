package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

func proveAllEdits(h *editHandler) { h.proven = func(*http.Request) bool { return true } }

func provenUserEditHandler(root string) *editHandler {
	h := newEditHandler(root, true)
	proveAllEdits(h)
	return h
}

func TestPermissionProof_UserModeLooseningNeedsProof(t *testing.T) {
	original := "name: defaults\npermissions:\n  default-mode: default\n"
	h, _, source := userModeHandler(t, original)
	file := filepath.Join(source, "settings", "defaults.yaml")
	for _, mode := range []string{"acceptEdits", "plan", "auto", "bypassPermissions"} {
		code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "value": mode, "expected": "default"})
		if code != http.StatusForbidden || !strings.Contains(body, "agnostic-ai view --scope user") {
			t.Errorf("%s without proof = %d %s", mode, code, body)
		}
	}
	if got := readProjectFile(t, file); got != original {
		t.Fatalf("a refused save changed the file: %q", got)
	}
	proveAllEdits(h)
	if code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "value": "bypassPermissions", "expected": "default"}); code != http.StatusOK {
		t.Fatalf("with proof = %d %s", code, body)
	}
	if got := permissionModeIn(t, file); got != "bypassPermissions" {
		t.Fatalf("default-mode = %v", got)
	}
}

func TestPermissionProof_UserModeOnAnEmptyHomeNeedsProof(t *testing.T) {
	h, _, source := userModeHandler(t, "")
	code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "target": "all", "value": "bypassPermissions", "expected": nil})
	if code != http.StatusForbidden {
		t.Fatalf("save = %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(source, "settings", "permissions.yaml")); !os.IsNotExist(err) {
		t.Fatalf("a refused save created the spec: %v", err)
	}
}

func TestPermissionProof_UserModeTighteningNeedsNoProof(t *testing.T) {
	h, _, source := userModeHandler(t, "name: defaults\npermissions:\n  default-mode: bypassPermissions\n")
	file := filepath.Join(source, "settings", "defaults.yaml")
	steps := []struct {
		value    any
		expected any
	}{{"auto", "bypassPermissions"}, {"acceptEdits", "auto"}, {nil, "acceptEdits"}, {"dontAsk", nil}, {"manual", "dontAsk"}, {"bypassPermissions", "manual"}}
	for _, step := range steps {
		if step.value == "bypassPermissions" {
			proveAllEdits(h)
		}
		if code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "value": step.value, "expected": step.expected}); code != http.StatusOK {
			t.Fatalf("%v = %d %s", step.value, code, body)
		}
		h.proven = nil
	}
	for _, step := range []struct{ value, expected string }{{"plan", "bypassPermissions"}, {"default", "plan"}} {
		if code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "value": step.value, "expected": step.expected}); code != http.StatusOK {
			t.Fatalf("%v = %d %s", step.value, code, body)
		}
	}
	if got := permissionModeIn(t, file); got != "default" {
		t.Fatalf("default-mode = %v", got)
	}
}

func TestPermissionProof_UserPersonalModeComparesWithTheSharedMode(t *testing.T) {
	h, _, source := userModeHandler(t, "name: defaults\npermissions:\n  default-mode: bypassPermissions\n")
	if code, body := permissionModeRequest(t, h, map[string]any{"audience": "personal", "value": "plan", "expected": nil}); code != http.StatusOK {
		t.Fatalf("tighten = %d %s", code, body)
	}
	local := filepath.Join(source, "local", "settings", "defaults.yaml")
	saved := readProjectFile(t, local)
	if code, body := permissionModeRequest(t, h, map[string]any{"audience": "personal", "value": nil, "expected": "plan"}); code != http.StatusForbidden {
		t.Fatalf("clearing back to the shared bypassPermissions = %d %s", code, body)
	}
	if got := readProjectFile(t, local); got != saved {
		t.Fatalf("a refused clear changed the file: %q", got)
	}
}

func TestPermissionProof_UserListLooseningNeedsProof(t *testing.T) {
	silence(t)
	original := "name: defaults\npermissions:\n  allow: [read]\n  ask: [edit]\n  deny: [shell(rm -rf *)]\n"
	cases := []struct {
		name, key string
		rules     []string
		before    []string
	}{
		{"add allow", "permissions.allow", []string{"read", "Bash(*)"}, []string{"read"}},
		{"swap allow", "permissions.allow", []string{"Bash(*)"}, []string{"read"}},
		{"drop ask", "permissions.ask", nil, []string{"edit"}},
		{"drop deny", "permissions.deny", []string{}, []string{"shell(rm -rf *)"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := editHome(t)
			file := filepath.Join(root, "settings", "native.yaml")
			writeFile(t, file, original)
			h := &editHandler{root: root, userLevel: true}
			body := map[string]any{"audience": "shared", "key": c.key, "rules": c.rules, "before": c.before}
			proposed := permissionPreviewRequest(t, h, body)
			if rec := permissionApplyRequest(t, h, body, proposed); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "agnostic-ai view --scope user") {
				t.Fatalf("apply without proof = %d %s", rec.Code, rec.Body)
			}
			if got := readProjectFile(t, file); got != original {
				t.Fatalf("a refused apply changed the file: %q", got)
			}
			proveAllEdits(h)
			if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusOK {
				t.Fatalf("apply with proof = %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestPermissionProof_UserListTighteningNeedsNoProof(t *testing.T) {
	silence(t)
	root := editHome(t)
	file := filepath.Join(root, "settings", "native.yaml")
	writeFile(t, file, "name: defaults\npermissions:\n  allow: [read, edit]\n")
	h := &editHandler{root: root, userLevel: true}
	for _, body := range []map[string]any{
		{"audience": "shared", "key": "permissions.deny", "rules": []string{"shell(rm -rf *)"}, "before": nil},
		{"audience": "shared", "key": "permissions.ask", "rules": []string{"shell(git push:*)"}, "before": nil},
		{"audience": "shared", "key": "permissions.allow", "rules": []string{"read"}, "before": []string{"read", "edit"}},
		{"audience": "shared", "key": "permissions.allow", "rules": nil, "before": []string{"read"}},
	} {
		if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusOK {
			t.Fatalf("%v = %d %s", body, rec.Code, rec.Body)
		}
	}
	got := readProjectFile(t, file)
	if strings.Contains(got, "allow") || !strings.Contains(got, "shell(rm -rf *)") || !strings.Contains(got, "shell(git push:*)") {
		t.Fatalf("file = %q", got)
	}
}

func TestPermissionProof_UserPersonalListComparesWithTheSharedList(t *testing.T) {
	silence(t)
	root := editHome(t)
	writeFile(t, filepath.Join(root, "settings", "native.yaml"), "name: native\npermissions:\n  deny: [shell(rm -rf *)]\n")
	h := &editHandler{root: root, userLevel: true}
	body := map[string]any{"audience": "personal", "path": "settings/native.yaml", "key": "permissions.deny", "rules": []string{"edit"}, "before": nil}
	if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusForbidden {
		t.Fatalf("a personal deny list without the shared rule = %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(root, "local", "settings", "native.yaml")); !os.IsNotExist(err) {
		t.Fatalf("a refused apply wrote the local file: %v", err)
	}
	body["rules"] = []string{"shell(rm -rf *)", "edit"}
	if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusOK {
		t.Fatalf("a personal deny list that keeps the shared rule = %d %s", rec.Code, rec.Body)
	}
}

func TestPermissionProof_SyncPlanNamesTheModeAndRules(t *testing.T) {
	silence(t)
	legacy := adapters.DefaultNotes()
	legacy.ResetCoverageNotes()
	t.Cleanup(legacy.ResetCoverageNotes)
	h, source := settingsFixture(t, "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(source, "settings", "permissions.yaml"), "name: permissions\npermissions:\n  default-mode: bypassPermissions\n  allow: [Bash(*)]\n  additionalDirectories: [docs]\n")
	plan := func() (string, []string) {
		rec := postEdit(t, h, settingsSyncPath, `{"action":"plan"}`, withSecret(settingsTestSecret))
		if rec.Code != http.StatusOK {
			t.Fatalf("plan = %d %s", rec.Code, rec.Body)
		}
		var got struct {
			ID          string   `json:"id"`
			Permissions []string `json:"permissions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got.ID, got.Permissions
	}
	id, permissions := plan()
	if got := legacy.PendingCoverageNotes(); len(got) != 0 {
		t.Errorf("the plan display queued notes in the shared collector: %+v", got)
	}
	for _, want := range []string{"permissions.default-mode: bypassPermissions", "permissions.allow: Bash(*)"} {
		if !slices.Contains(permissions, want) {
			t.Errorf("plan permissions = %q; want %q", permissions, want)
		}
	}
	writeFile(t, filepath.Join(source, "settings", "permissions.yaml"), "name: permissions\npermissions:\n  default-mode: acceptEdits\n  allow: [Bash(*)]\n")
	if again, _ := plan(); again == id {
		t.Error("the plan id stayed the same when the mode changed")
	}
}

func TestPermissionModeLoosened(t *testing.T) {
	for _, c := range []struct {
		before, after string
		want          bool
	}{
		{"bypassPermissions", "default", false},
		{"bypassPermissions", "plan", false},
		{"auto", "plan", false},
		{"manual", "default", false},
		{"dontAsk", "dontAsk", false},
		{"default", "dontAsk", false},
		{"dontAsk", "manual", false},
		{"acceptEdits", "dontAsk", false},
		{"plan", "default", false},
		{"plan", "dontAsk", false},
		{"default", "acceptEdits", true},
		{"default", "plan", true},
		{"dontAsk", "plan", true},
		{"plan", "acceptEdits", true},
		{"acceptEdits", "plan", true},
		{"plan", "auto", true},
		{"auto", "bypassPermissions", true},
		{"", "plan", true},
		{"default", "yolo", true},
	} {
		if got := permissionModeLoosened(c.before, c.after); got != c.want {
			t.Errorf("%q -> %q = %v; want %v", c.before, c.after, got, c.want)
		}
	}
}

func TestPermissionProof_UserModeClearComparesWithTheOtherSpecs(t *testing.T) {
	h, _, source := userModeHandler(t, "")
	writeFile(t, filepath.Join(source, "settings", "aaa.yaml"), "name: aaa\npermissions:\n  default-mode: bypassPermissions\n")
	later := filepath.Join(source, "settings", "zzz.yaml")
	original := "name: zzz\npermissions:\n  default-mode: plan\n"
	writeFile(t, later, original)
	code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "path": "settings/zzz.yaml", "value": nil, "expected": "plan"})
	if code != http.StatusForbidden {
		t.Fatalf("clearing the later plan mode over an earlier bypassPermissions = %d %s", code, body)
	}
	if got := readProjectFile(t, later); got != original {
		t.Fatalf("a refused clear changed the file: %q", got)
	}
	writeFile(t, filepath.Join(source, "settings", "aaa.yaml"), "name: aaa\npermissions:\n  default-mode: default\n")
	if code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "path": "settings/zzz.yaml", "value": nil, "expected": "plan"}); code != http.StatusOK {
		t.Fatalf("clearing over an earlier default = %d %s", code, body)
	}
}

func TestPermissionProof_UserNativeSwitchNeedsProof(t *testing.T) {
	silence(t)
	source := editHome(t)
	file := filepath.Join(source, "settings", "native.yaml")
	original := readProjectFile(t, file)
	h := newEditHandler(source, true)
	body := `{"audience":"shared","path":"settings/native.yaml","key":"x-claude.verbose","value":true}`
	if rec := postEdit(t, h, editValuePath, body, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("native switch without proof = %d %s", rec.Code, rec.Body)
	}
	if got := readProjectFile(t, file); got != original {
		t.Fatalf("a refused switch changed the file: %q", got)
	}
	proveAllEdits(h)
	if rec := postEdit(t, h, editValuePath, body, nil); rec.Code != http.StatusOK {
		t.Fatalf("native switch with proof = %d %s", rec.Code, rec.Body)
	}
}

func TestPermissionProof_UserModeClearComparesOnlyTheToolsTheSpecReaches(t *testing.T) {
	h, _, source := userModeHandler(t, "")
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codebuddy]\n")
	writeFile(t, filepath.Join(source, "settings", "aaa.yaml"), "name: aaa\ntargets: [codebuddy]\npermissions:\n  default-mode: bypassPermissions\n")
	later := filepath.Join(source, "settings", "zzz.yaml")
	writeFile(t, later, "name: zzz\ntargets: [claude]\npermissions:\n  default-mode: acceptEdits\n")
	if code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "path": "settings/zzz.yaml", "value": "bypassPermissions", "expected": "acceptEdits"}); code != http.StatusForbidden {
		t.Fatalf("loosening the claude spec = %d %s", code, body)
	}
	if code, body := permissionModeRequest(t, h, map[string]any{"audience": "shared", "path": "settings/zzz.yaml", "value": nil, "expected": "acceptEdits"}); code != http.StatusOK {
		t.Fatalf("clearing the claude spec's acceptEdits to default = %d %s", code, body)
	}
}

func TestPermissionProof_UserAskRuleKeptByADenyRuleNeedsNoProof(t *testing.T) {
	silence(t)
	root := editHome(t)
	writeFile(t, filepath.Join(root, "settings", "native.yaml"), "name: native\npermissions:\n  ask: [edit, read]\n")
	h := &editHandler{root: root, userLevel: true}
	for _, body := range []map[string]any{
		{"audience": "shared", "key": "permissions.deny", "rules": []string{"edit"}, "before": nil},
		{"audience": "shared", "key": "permissions.ask", "rules": []string{"read"}, "before": []string{"edit", "read"}},
	} {
		if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusOK {
			t.Fatalf("%v = %d %s", body, rec.Code, rec.Body)
		}
	}
	body := map[string]any{"audience": "shared", "key": "permissions.ask", "rules": []string{}, "before": []string{"read"}}
	if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusForbidden {
		t.Fatalf("dropping an ask rule no deny rule covers = %d %s", rec.Code, rec.Body)
	}
	body = map[string]any{"audience": "shared", "key": "permissions.deny", "rules": []string{}, "before": []string{"edit"}}
	if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusForbidden {
		t.Fatalf("dropping a deny rule = %d %s", rec.Code, rec.Body)
	}
}

func TestPermissionProof_UserAskRuleDeniedOnlyInTheSharedFileNeedsProofWhenThePersonalFileClearsDeny(t *testing.T) {
	silence(t)
	root := editHome(t)
	file := filepath.Join(root, "settings", "native.yaml")
	original := "name: native\npermissions:\n  allow: [edit]\n  ask: [edit]\n  deny: [edit]\n"
	writeFile(t, file, original)
	writeFile(t, filepath.Join(root, "local", "settings", "native.yaml"), "permissions:\n  deny: []\n")
	h := &editHandler{root: root, userLevel: true}
	body := map[string]any{"audience": "shared", "path": "settings/native.yaml", "key": "permissions.ask", "rules": []string{}, "before": []string{"edit"}}
	if rec := permissionApplyRequest(t, h, body, permissionPreviewRequest(t, h, body)); rec.Code != http.StatusForbidden {
		t.Fatalf("dropping an ask rule only the overlaid deny list covers = %d %s", rec.Code, rec.Body)
	}
	if got := readProjectFile(t, file); got != original {
		t.Fatalf("a refused apply changed the file: %q", got)
	}
}

func TestPermissionProof_UserEditTargetsEnableNeedsProofWhenSpecsLoosenTheTool(t *testing.T) {
	cases := []struct{ name, spec string }{
		{"mode", "name: perms\npermissions:\n  default-mode: bypassPermissions\n"},
		{"allow rule", "name: perms\npermissions:\n  allow: [shell]\n"},
		{"native switch", "name: perms\nx-claude:\n  sandbox:\n    enabled: false\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _, source := userModeHandler(t, "")
			config := filepath.Join(source, "agnostic-ai.yaml")
			original := "version: 1\ntargets: [codebuddy]\n"
			writeFile(t, config, original)
			writeFile(t, filepath.Join(source, "settings", "perms.yaml"), c.spec)
			body := `{"audience":"shared","name":"claude","enabled":true}`
			if rec := postEdit(t, h, editTargetsPath, body, nil); rec.Code != http.StatusForbidden {
				t.Fatalf("enable without proof = %d %s", rec.Code, rec.Body)
			}
			if got := readProjectFile(t, config); got != original {
				t.Fatalf("a refused enable changed the config: %q", got)
			}
			proveAllEdits(h)
			if rec := postEdit(t, h, editTargetsPath, body, nil); rec.Code != http.StatusOK {
				t.Fatalf("enable with proof = %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestPermissionProof_UserEditTargetsEnableNeedsProofWhenAUserSpecReachesTheTool(t *testing.T) {
	cases := []struct{ name, tool, file, spec string }{
		{"agent mode", "claude", "agents/x.md", "---\nname: x\ndescription: Does x.\npermissionMode: bypassPermissions\n---\n\nX.\n"},
		{"agent hooks", "claude", "agents/x.md", "---\nname: x\ndescription: Does x.\nhooks:\n  PreToolUse:\n    - matcher: Bash\n      hooks:\n        - type: command\n          command: run-me\n---\n\nX.\n"},
		{"agent MCP servers", "claude", "agents/x.md", "---\nname: x\ndescription: Does x.\nmcpServers: [docs]\n---\n\nX.\n"},
		{"agent native permission", "opencode", "agents/x.md", "---\nname: x\ndescription: Does x.\nx-opencode:\n  permission:\n    bash: allow\n    edit: allow\n---\n\nX.\n"},
		{"plain agent", "claude", "agents/x.md", "---\nname: x\ndescription: Does x.\n---\n\nX.\n"},
		{"skill allowed tools", "claude", "skills/run/SKILL.md", "---\nname: run\ndescription: Runs things.\nallowed-tools: [shell]\n---\n\nRun.\n"},
		{"hook", "claude", "hooks/guard.yaml", "event: PreToolUse\nmatcher: Bash\ncommand: guard-env\n"},
		{"MCP server", "claude", "mcps/docs.yaml", "name: docs\ncommand: docs-server\n"},
		{"settings", "claude", "settings/model.yaml", "name: model\nmodel: opus\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _, source := userModeHandler(t, "")
			config := filepath.Join(source, "agnostic-ai.yaml")
			writeFile(t, config, "version: 1\ntargets: [codebuddy]\n")
			writeFile(t, filepath.Join(source, filepath.FromSlash(c.file)), c.spec)
			body := `{"audience":"shared","name":"` + c.tool + `","enabled":true}`
			if rec := postEdit(t, h, editTargetsPath, body, nil); rec.Code != http.StatusForbidden {
				t.Fatalf("enable without proof = %d %s", rec.Code, rec.Body)
			}
			if got := readProjectFile(t, config); got != "version: 1\ntargets: [codebuddy]\n" {
				t.Fatalf("a refused enable changed the config: %q", got)
			}
		})
	}
}

func TestPermissionProof_UserEditTargetsEnableNeedsNoProofWithOnlyRules(t *testing.T) {
	for name, rule := range map[string]string{"fresh home": "", "rules only": "Be brief.\n"} {
		t.Run(name, func(t *testing.T) {
			h, _, source := userModeHandler(t, "")
			writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [codebuddy]\n")
			if rule != "" {
				writeFile(t, filepath.Join(source, "rules", "style.md"), rule)
			}
			if rec := postEdit(t, h, editTargetsPath, `{"audience":"shared","name":"claude","enabled":true}`, nil); rec.Code != http.StatusOK {
				t.Fatalf("enable = %d %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestPermissionProof_UserEditTargetsEnableNeedsNoProofForAPlainTool(t *testing.T) {
	h, _, source := userModeHandler(t, "name: perms\ntargets: [codebuddy]\npermissions:\n  default-mode: bypassPermissions\n  allow: [shell]\n")
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [codebuddy]\n")
	for _, body := range []string{
		`{"audience":"shared","name":"claude","enabled":true}`,
		`{"audience":"shared","name":"claude","enabled":true}`,
		`{"audience":"shared","name":"codebuddy","enabled":false}`,
	} {
		if rec := postEdit(t, h, editTargetsPath, body, nil); rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
}

func TestPermissionProof_UserEditTargetsResetThatBringsAToolBackNeedsProof(t *testing.T) {
	h, _, source := userModeHandler(t, "name: perms\npermissions:\n  default-mode: bypassPermissions\n")
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codebuddy]\n")
	local := filepath.Join(source, "local", "agnostic-ai.yaml")
	writeFile(t, local, "targets: [codebuddy]\n")
	if rec := postEdit(t, h, editTargetsPath, `{"audience":"personal","reset":true}`, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("reset without proof = %d %s", rec.Code, rec.Body)
	}
	if got := readProjectFile(t, local); got != "targets: [codebuddy]\n" {
		t.Fatalf("a refused reset changed the file: %q", got)
	}
}

func TestPermissionProof_UserEditTargetsWithABrokenSpec(t *testing.T) {
	h, _, source := userModeHandler(t, "name: bad\npermissions: [\n")
	config := filepath.Join(source, "agnostic-ai.yaml")
	writeFile(t, config, "version: 1\ntargets: [codebuddy]\n")
	if rec := postEdit(t, h, editTargetsPath, `{"audience":"shared","name":"claude","enabled":true}`, nil); rec.Code == http.StatusOK {
		t.Fatalf("enable without proof = %d %s", rec.Code, rec.Body)
	}
	if got := readProjectFile(t, config); got != "version: 1\ntargets: [codebuddy]\n" {
		t.Fatalf("a refused enable changed the config: %q", got)
	}
}
