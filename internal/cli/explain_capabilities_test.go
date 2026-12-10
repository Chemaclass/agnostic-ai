package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestExplainCapabilities_AgentListsNativeNamesAndWidening(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindAgent, Meta: map[string]any{"can": []any{"read", "edit", "mcp:github/get_issue"}}}
	got := explainCapabilities(entry, &config.Config{Targets: []string{"kiro", "gemini", "codex"}})
	var out bytes.Buffer
	printExplainCapabilities(&out, got)
	for _, want := range []string{"[kiro] can: read → read", "[kiro] can: edit → write", "delete_file", "[kiro] can: mcp:github/get_issue → @github/get_issue", "[gemini] can: read → read_file", "[codex] can: read → unsupported"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, out.String())
		}
	}
}

func TestExplainCapabilities_SettingsPreservesRuleAndList(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindSettings, Meta: map[string]any{"permissions": map[string]any{"deny": []any{"edit(.env)"}, "allow": []any{"read(src/**)"}}}}
	got := explainCapabilities(entry, &config.Config{Targets: []string{"claude"}})
	var out bytes.Buffer
	printExplainCapabilities(&out, got)
	for _, want := range []string{"[claude] permissions.allow: read(src/**) → Read(src/**)", "[claude] permissions.deny: edit(.env) → Edit(.env)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, out.String())
		}
	}
}

func TestExplainCapabilities_NativeAgentOverrideWins(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindAgent, Meta: map[string]any{"can": []any{"edit"}, "x-kiro": map[string]any{"tools": []any{"read"}}}}
	got := explainCapabilities(entry, &config.Config{Targets: []string{"kiro"}})
	var out bytes.Buffer
	printExplainCapabilities(&out, got)
	if !strings.Contains(out.String(), "[kiro] x-kiro.tools: read → read") || strings.Contains(out.String(), "delete_file") {
		t.Errorf("override must bypass capability mapping:\n%s", out.String())
	}
}

func TestExplain_AgentCapabilitiesJSONWorksInErrorMode(t *testing.T) {
	dir := setupExplainFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := os.WriteFile("agnostic-ai.yaml", []byte("version: 1\nsources:\n  agents: agents\n  rules: rules\ntargets: [claude, kiro]\non-unsupported: error\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("agents", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("agents/writer.md", []byte("---\nname: writer\ndescription: Edit source files.\ncan: [edit]\n---\nEdit the requested file.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "agents/writer.md", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("explain in error mode: %v", err)
	}
	var got explainOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode explain: %v", err)
	}
	if len(got.Capabilities) != 2 {
		t.Fatalf("capabilities = %+v, want two targets", got.Capabilities)
	}
	if got.Capabilities[1].Target != "kiro" || got.Capabilities[1].Capability != "edit" || len(got.Capabilities[1].Widening) == 0 {
		t.Errorf("Kiro capability = %+v, want edit with widening", got.Capabilities[1])
	}
}

func TestExplainCapabilities_SettingsNativeOverridesMatchEmission(t *testing.T) {
	cases := []struct{ target, key, nativeKey string }{
		{"kilo", "permission", "read"},
		{"opencode", "permission", "read"},
		{"windsurf", "permissions", "deny"},
	}
	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			var override map[string]any
			if tc.target == "windsurf" {
				override = map[string]any{"deny": []any{"Read"}}
			} else {
				override = map[string]any{"read": "deny"}
			}
			entry := spec.Entry{Kind: spec.KindSettings, Name: "policy", Path: "settings/policy.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"read"}}, "x-" + tc.target: map[string]any{tc.key: override}}}
			cfg := &config.Config{Targets: []string{tc.target}, OnUnsupported: "silent"}
			got := explainCapabilities(entry, cfg)
			expectedNative := "deny"
			if tc.target == "windsurf" {
				expectedNative = "allow: null"
			}
			if len(got) != 1 || got[0].Override == "" || len(got[0].Widening) != 0 || !strings.Contains(strings.Join(got[0].Native, " "), expectedNative) {
				t.Errorf("native override report=%+v,want %s with override", got, expectedNative)
			}
			adapter, err := adapters.Resolve(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			files, err := captureEmit(adapter, spec.Bundle{Settings: []spec.Entry{entry}}, cfg, adapters.DiscardNotes)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, file := range files {
				if strings.Contains(file.Content, `"`+tc.nativeKey+`"`) && strings.Contains(file.Content, `"deny"`) {
					found = true
				}
			}
			if !found {
				t.Errorf("native deny missing from captured output: %+v", files)
			}
		})
	}
}

func TestExplainCapabilities_KiloAgentNativePermissionWins(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindAgent, Name: "reader", Path: "agents/reader.md", Meta: map[string]any{"can": []any{"read"}, "x-kilo": map[string]any{"permission": map[string]any{"read": "deny"}}}}
	got := explainCapabilities(entry, &config.Config{Targets: []string{"kilo"}})
	if len(got) != 1 || got[0].Override != "x-kilo.permission" || !strings.Contains(strings.Join(got[0].Native, " "), "deny") {
		t.Errorf("native agent permission = %+v, want read deny override", got)
	}
	adapter, err := adapters.Resolve("kilo")
	if err != nil {
		t.Fatal(err)
	}
	files, err := captureEmit(adapter, spec.Bundle{Agents: []spec.Entry{entry}}, &config.Config{Targets: []string{"kilo"}, OnUnsupported: "silent"}, adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range files {
		if strings.Contains(file.Content, "read: deny") {
			found = true
		}
	}
	if !found {
		t.Errorf("native agent read deny missing: %+v", files)
	}
}

func TestExplainCapabilities_CodexUsesWholePermissionPolicy(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindSettings, Name: "policy", Path: "settings/policy.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"shell(git push)"}}}}
	exclusion := spec.Entry{Kind: spec.KindSettings, Name: "deny", Path: "settings/deny.yaml", Meta: map[string]any{"permissions": map[string]any{"deny": []any{"shell(git *)"}}}}
	cfg := &config.Config{Targets: []string{"codex"}, Outputs: map[string]config.Output{"codex": {ExecPoliciesFromPermissions: true}}}
	got := explainCapabilities(entry, cfg, entry, exclusion)
	if len(got) != 1 || !got[0].Supported || len(got[0].Widening) != 0 {
		t.Errorf("excluded Codex allow = %+v, want supported without widening", got)
	}
	cfg.Outputs["codex"] = config.Output{ExecPoliciesFromPermissions: true, ExecPolicies: []config.CodexExecPolicy{}}
	got = explainCapabilities(entry, cfg, entry)
	if len(got) != 1 || got[0].Override == "" || len(got[0].Native) != 0 || len(got[0].Widening) != 0 {
		t.Errorf("authoritative empty Codex policies = %+v, want override with no portable prefix", got)
	}
}

func TestExplainCapabilities_AugmentNativeRulePrecedesPortableAllow(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindSettings, Name: "policy", Path: "settings/policy.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"read"}}, "x-augment": map[string]any{"toolPermissions": []any{map[string]any{"toolName": "read", "permission": map[string]any{"type": "deny"}}}}}}
	cfg := &config.Config{Targets: []string{"augment"}, OnUnsupported: "silent"}
	got := explainCapabilities(entry, cfg)
	if len(got) != 1 || got[0].Override == "" || !strings.Contains(strings.Join(got[0].Native, " "), "deny") {
		t.Errorf("Augment native policy = %+v, want earlier deny", got)
	}
	adapter, err := adapters.Resolve("augment")
	if err != nil {
		t.Fatal(err)
	}
	files, err := captureEmit(adapter, spec.Bundle{Settings: []spec.Entry{entry}}, cfg, adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range files {
		deny, allow := strings.Index(file.Content, `"type": "deny"`), strings.Index(file.Content, `"type": "allow"`)
		if deny >= 0 && allow > deny {
			found = true
		}
	}
	if !found {
		t.Errorf("native deny must precede portable allow: %+v", files)
	}
}

func TestExplainCapabilities_DroppedNativeToolListsStayUnsupported(t *testing.T) {
	for _, target := range []string{"codex", "cursor"} {
		t.Run(target, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindAgent, Name: "reader", Meta: map[string]any{"can": []any{"read"}, "x-" + target: map[string]any{"tools": []any{"Read"}}}}
			got := explainCapabilities(entry, &config.Config{Targets: []string{target}})
			if len(got) != 1 || got[0].Supported || len(got[0].Native) != 0 {
				t.Errorf("dropped native tool list report=%+v,want unsupported without native output", got)
			}
			translated := adapters.TranslateAgentCapabilityIn(target, "read", entry)
			if translated.Supported || len(translated.Native) != 0 {
				t.Errorf("dropped native tools translation=%+v,want unsupported", translated)
			}
		})
	}
}

func TestExplainCapabilities_CodexNativeToolMapMatchesEmission(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindAgent, Name: "reader", Path: "agents/reader.md", Meta: map[string]any{"description": "Read source.", "x-codex": map[string]any{"tools": map[string]any{"web_search": false}}}}
	got := explainCapabilities(entry, &config.Config{Targets: []string{"codex"}})
	if len(got) != 1 || !got[0].Supported || got[0].Override != "x-codex.tools" || !strings.Contains(strings.Join(got[0].Native, " "), "web_search") {
		t.Errorf("native tool map report=%+v,want emitted tools configuration", got)
	}
	adapter, err := adapters.Resolve("codex")
	if err != nil {
		t.Fatal(err)
	}
	files, err := captureEmit(adapter, spec.Bundle{Agents: []spec.Entry{entry}}, &config.Config{Targets: []string{"codex"}, OnUnsupported: "silent"}, adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range files {
		if strings.Contains(file.Content, "[tools]") && strings.Contains(file.Content, "web_search = false") {
			found = true
		}
	}
	if !found {
		t.Errorf("native Codex tool table absent: %+v", files)
	}
}

func TestExplainCapabilities_CodexDroppedExactAllowHasNoNativePrefix(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindSettings, Name: "policy", Path: "settings/policy.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"shell(git push)"}}}}
	cfg := &config.Config{Targets: []string{"codex"}, OnUnsupported: "silent", Outputs: map[string]config.Output{"codex": {ExecPoliciesFromPermissions: true}}}
	got := explainCapabilities(entry, cfg, entry)
	if len(got) != 1 || got[0].Supported || len(got[0].Native) != 0 || len(got[0].Widening) == 0 {
		t.Errorf("dropped exact allow=%+v,want unsupported with no native prefix and widening reason", got)
	}
	translated := adapters.TranslatePermissionCapability("codex", "allow", "shell(git push)", cfg)
	if translated.Supported || len(translated.Native) != 0 {
		t.Errorf("context-free exact allow=%+v,want unsupported", translated)
	}
	adapter, err := adapters.Resolve("codex")
	if err != nil {
		t.Fatal(err)
	}
	files, err := captureEmit(adapter, spec.Bundle{Settings: []spec.Entry{entry}}, cfg, adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.Contains(file.Content, "prefix_rule(pattern = [\"git\", \"push\"]") {
			t.Errorf("dropped exact allow still emits prefix: %s", file.Content)
		}
	}
}

func TestExplainCapabilities_CodexCoveredExactAllowKeepsNativePrefix(t *testing.T) {
	cases := []struct{ list, rule string }{
		{"deny", "shell(git *)"},
		{"ask", "shell(git *)"},
		{"allow", "shell(git *)"},
	}
	for _, tc := range cases {
		t.Run(tc.list, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindSettings, Name: "policy", Path: "settings/policy.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"shell(git push)"}}}}
			covering := spec.Entry{Kind: spec.KindSettings, Name: "covering", Path: "settings/covering.yaml", Meta: map[string]any{"permissions": map[string]any{tc.list: []any{tc.rule}}}}
			cfg := &config.Config{Targets: []string{"codex"}, OnUnsupported: "silent", Outputs: map[string]config.Output{"codex": {ExecPoliciesFromPermissions: true}}}
			got := explainCapabilities(entry, cfg, entry, covering)
			if len(got) != 1 || !got[0].Supported || len(got[0].Native) == 0 || len(got[0].Widening) != 0 {
				t.Errorf("covered exact allow=%+v,want supported prefix without widening", got)
			}
		})
	}
}

func TestExplainCapabilities_KiloPermissionOverrideReplacesMapping(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindAgent, Name: "reader", Meta: map[string]any{"tools": []any{"Read"}, "x-kilo": map[string]any{"permission": map[string]any{"read": "deny"}}}}
	got := explainCapabilities(entry, &config.Config{Targets: []string{"kilo"}})
	if len(got) != 1 || got[0].Capability != "native configuration" || got[0].Override != "x-kilo.permission" {
		t.Errorf("report=%+v,want one native configuration row for x-kilo.permission", got)
	}
}

func TestExplainCapabilities_OpenCodePermissionOverride(t *testing.T) {
	mapped := spec.Entry{Kind: spec.KindAgent, Name: "reader", Meta: map[string]any{"tools": []any{"Read"}, "x-opencode": map[string]any{"permission": map[string]any{"bash": "deny"}}}}
	got := explainCapabilities(mapped, &config.Config{Targets: []string{"opencode"}})
	var override, portable bool
	for _, row := range got {
		override = override || row.Override == "x-opencode.permission" && row.Capability == "native configuration"
		portable = portable || row.Capability == "Read" && row.Field == "tools" && row.Override == ""
	}
	if !override || !portable {
		t.Errorf("map override report=%+v,want native configuration row plus unoverridden portable Read row", got)
	}
	covered := spec.Entry{Kind: spec.KindAgent, Name: "reader", Meta: map[string]any{"tools": []any{"Read"}, "x-opencode": map[string]any{"permission": map[string]any{"read": "deny"}}}}
	for _, row := range explainCapabilities(covered, &config.Config{Targets: []string{"opencode"}}) {
		if row.Capability == "Read" && row.Override != "x-opencode.permission" {
			t.Errorf("Read row=%+v,want override when the map sets read", row)
		}
	}
	scalar := spec.Entry{Kind: spec.KindAgent, Name: "reader", Meta: map[string]any{"tools": []any{"Read"}, "x-opencode": map[string]any{"permission": "deny"}}}
	got = explainCapabilities(scalar, &config.Config{Targets: []string{"opencode"}})
	if len(got) != 1 || got[0].Override != "x-opencode.permission" {
		t.Errorf("scalar override report=%+v,want only the override row", got)
	}
}

func TestExplainCapabilities_NativeToolOverrideKeyMatchesAdapter(t *testing.T) {
	for _, tc := range []struct{ target, key string }{
		{"vibe", "enabled_tools"},
		{"windsurf", "allowed-tools"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindAgent, Name: "reader", Meta: map[string]any{"tools": []any{"Read"}, "x-" + tc.target: map[string]any{tc.key: []any{"grep"}}}}
			got := explainCapabilities(entry, &config.Config{Targets: []string{tc.target}})
			if len(got) != 1 || !got[0].Supported || got[0].Override != "x-"+tc.target+"."+tc.key {
				t.Errorf("report=%+v,want override x-%s.%s", got, tc.target, tc.key)
			}
			translated := adapters.TranslateAgentCapabilityIn(tc.target, "Read", entry)
			if translated.Override != "x-"+tc.target+"."+tc.key {
				t.Errorf("translation=%+v,want override x-%s.%s", translated, tc.target, tc.key)
			}
		})
	}
}

func TestExplainCapabilities_PermissionAgentRowsMatchSyncedKeys(t *testing.T) {
	for _, target := range []string{"opencode", "kilo"} {
		t.Run(target, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindAgent, Name: "reader", Path: "agents/reader.md", Meta: map[string]any{"description": "Read source.", "tools": []any{"Read", "Bash"}}}
			cfg := &config.Config{Targets: []string{target}, OnUnsupported: "silent"}
			adapter, err := adapters.Resolve(target)
			if err != nil {
				t.Fatal(err)
			}
			files, err := captureEmit(adapter, spec.Bundle{Agents: []spec.Entry{entry}}, cfg, adapters.DiscardNotes)
			if err != nil {
				t.Fatal(err)
			}
			synced := ""
			for _, file := range files {
				if strings.HasSuffix(filepath.ToSlash(file.Path), "agents/reader.md") {
					synced = file.Content
				}
			}
			rows := explainCapabilities(entry, cfg)
			if len(rows) != 2 || synced == "" {
				t.Fatalf("rows=%+v synced=%q,want two rows and a synced agent", rows, synced)
			}
			for _, row := range rows {
				if !row.Supported || len(row.Native) != 1 {
					t.Errorf("row=%+v,want one supported native name", row)
					continue
				}
				if !strings.Contains(synced, "\n  "+row.Native[0]+":") {
					t.Errorf("explain reports %q but the synced agent has no such permission key:\n%s", row.Native[0], synced)
				}
			}
		})
	}
}
