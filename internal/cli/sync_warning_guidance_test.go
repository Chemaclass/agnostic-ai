package cli

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSyncUser_NativeHookProjectionDoesNotQueueLegacyNotes(t *testing.T) {
	home, source := userAgentTestHome(t)
	legacy := adapters.DefaultNotes()
	legacy.ResetCoverageNotes()
	t.Cleanup(legacy.ResetCoverageNotes)
	writeFile(t, filepath.Join(source, "hooks", "cline-review.yaml"), "name: cline-review\ntarget: cline\nevent: PreToolUse\nmatcher: Edit\ntimeout: 10\ncommand: echo cline-review\n")
	writeFile(t, filepath.Join(source, "hooks", "copilot-review.yaml"), "name: copilot-review\ntarget: copilot\nevent: preToolUse\nmatcher: Bash\ncommand: echo copilot-review\n")

	_, warnings, err := runUserAgentTest("--only", "cline,copilot")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(warnings, "has no effect on cline") || strings.Contains(warnings, "has no effect on copilot") {
		t.Errorf("user sync printed project renderer notes:\n%s", warnings)
	}
	if got := legacy.PendingCoverageNotes(); len(got) != 0 {
		t.Errorf("user sync left renderer notes in the legacy collector: %+v", got)
	}
	if got := readFile(t, filepath.Join(home, ".cline", "hooks", "PreToolUse")); !strings.Contains(got, "echo cline-review") {
		t.Errorf("Cline hook did not retain the command:\n%s", got)
	}
	if got := readFile(t, filepath.Join(home, ".copilot", "hooks", "agnostic-ai.json")); !strings.Contains(got, "echo copilot-review") {
		t.Errorf("Copilot hook did not retain the command:\n%s", got)
	}
}

func TestImportUser_VibeMCPComparisonDoesNotQueueLegacyNotes(t *testing.T) {
	home, source := userAgentTestHome(t)
	legacy := adapters.DefaultNotes()
	legacy.ResetCoverageNotes()
	t.Cleanup(legacy.ResetCoverageNotes)
	portable := filepath.Join(source, "mcps", "docs.yaml")
	native := filepath.Join(home, ".vibe", "config.toml")
	const server = "name: docs\ncommand: node\ndescription: Docs server.\n"
	const config = "[[mcp_servers]]\nname='docs'\ntransport='stdio'\ncommand='node'\n"
	writeFile(t, portable, server)
	writeFile(t, native, config)

	if _, warnings, err := runImportUserTest("vibe"); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	if got := legacy.PendingCoverageNotes(); len(got) != 0 {
		t.Errorf("Vibe MCP comparison left renderer notes in the legacy collector: %+v", got)
	}
	if readFile(t, portable) != server || readFile(t, native) != config {
		t.Error("comparison changed the matching MCP server files")
	}
}

func TestImportUser_CopilotMCPComparisonKeepsOnlyTheSkipWarning(t *testing.T) {
	home, _ := userAgentTestHome(t)
	legacy := adapters.DefaultNotes()
	legacy.ResetCoverageNotes()
	t.Cleanup(legacy.ResetCoverageNotes)
	native := filepath.Join(home, ".copilot", "mcp-config.json")
	const config = "{\"mcpServers\":{\"docs\":{\"command\":\"node\",\"disabled\":true}}}\n"
	writeFile(t, native, config)

	_, warnings, err := runImportUserTest("copilot")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnings, "skipped MCP server docs: its spec would not write back the same server") {
		t.Errorf("missing the import skip warning:\n%s", warnings)
	}
	if got := legacy.PendingCoverageNotes(); len(got) != 0 {
		t.Errorf("Copilot MCP comparison left renderer notes in the legacy collector: %+v", got)
	}
	if readFile(t, native) != config {
		t.Error("comparison changed the native MCP file")
	}
}

func TestSyncUser_UnsupportedAgentsGiveOneHomeConfigFix(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agents", "reviewer.md"), "---\nname: reviewer\n---\nReview.\n")
	_, warnings, err := runUserAgentTest("--only", "amp,zed,warp,crush")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(warnings, "fix:") != 1 {
		t.Errorf("want one fix for unsupported user-level agents: %s", warnings)
	}
	for _, want := range []string{filepath.Join(source, "agnostic-ai.yaml"), "`targets:`", "`targets-exclude:"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing user fix %q: %s", want, warnings)
		}
	}
	if strings.Contains(warnings, "agents: skill") || strings.Contains(warnings, "on-unsupported: silent") {
		t.Errorf("user-level agent fix must address target selection: %s", warnings)
	}
}

func TestSyncJSON_FieldSuggestionsMatchPlainSyncAndPreviewModes(t *testing.T) {
	for _, mode := range []string{"--check", "--plan", "--dry-run"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex, gemini]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\nargument-hint: '[version]'\nmetadata:\n  owner: team\ndisable-model-invocation: true\n---\nDeploy.\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"), "---\nname: reviewer\nreadonly: true\n---\nReview.\n")
			testutil.Chdir(t, dir)
			silence(t)
			captureLogOut(t)
			warner := captureNotes(t)

			preview := runSyncJSONDropsMode(t, mode)
			out := runSyncJSONDrops(t)
			if !slices.Equal(preview.Notes, out.Notes) {
				t.Errorf("%s suggestions differ from sync: %+v vs %+v", mode, preview.Notes, out.Notes)
			}
			if _, err := runCLI(t, "sync"); err != nil {
				t.Fatal(err)
			}
			wanted := map[string][]string{
				"argument-hint":            {"x-claude", "description"},
				"metadata":                 {"x-claude", "x-cursor"},
				"disable-model-invocation": {"invocation", "targets-exclude"},
				"readonly":                 {"read-only", "targets-exclude"},
				"sandbox_mode":             {"config.toml", "read-only", "x-codex: {sandbox_mode: null}"},
			}
			for field, parts := range wanted {
				found := false
				for _, note := range out.Notes {
					if !strings.HasPrefix(note.Message, "`"+field+"`") {
						continue
					}
					found = true
					for _, part := range parts {
						if !strings.Contains(note.Suggestion, part) {
							t.Errorf("%s suggestion lacks %q: %+v", field, part, note)
						}
					}
					if note.Suggestion == "" || !strings.Contains(warner.String(), "fix: "+note.Suggestion) {
						t.Errorf("%s JSON suggestion must match plain output: %+v\n%s", field, note, warner.String())
					}
					if strings.Contains(note.Suggestion, "on-unsupported: silent") || strings.Contains(note.Suggestion, "readonly: false") {
						t.Errorf("unsafe coverage suggestion: %+v", note)
					}
				}
				if !found {
					t.Errorf("no note for %s: %+v", field, out.Notes)
				}
			}
			warner.Reset()
			if _, err := runCLI(t, "sync"); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(warner.String(), "fix:") {
				t.Errorf("unchanged coverage notes repeated their fixes: %s", warner.String())
			}
		})
	}
}

func TestSyncUserJSON_SuggestionsIncludeSharedSkillLimitAndPreviewParity(t *testing.T) {
	for _, mode := range []string{"--check", "--plan", "--dry-run"} {
		t.Run(mode, func(t *testing.T) {
			_, source := userAgentTestHome(t)
			writeFile(t, filepath.Join(source, "skills", "deploy.md"), "---\nname: deploy\nargument-hint: '[version]'\nmetadata:\n  owner: team\ndisable-model-invocation: true\n---\nDeploy.\n")
			writeFile(t, filepath.Join(source, "agents", "reviewer.md"), "---\nname: reviewer\nreadonly: true\n---\nReview.\n")
			out, previewWarnings, _ := runUserAgentTest("--only", "claude,codex,cursor,amp,zed", "--json", mode)
			if previewWarnings != "" {
				t.Errorf("user-level JSON %s leaked diagnostics: %s", mode, previewWarnings)
			}
			var preview syncJSONDrops
			if err := json.Unmarshal([]byte(out), &preview); err != nil {
				t.Fatalf("decode user-level preview: %v\n%s", err, out)
			}
			actual, warnings, err := runUserAgentTest("--only", "claude,codex,cursor,amp,zed", "--json")
			if err != nil {
				t.Fatal(err)
			}
			var got syncJSONDrops
			if err := json.Unmarshal([]byte(actual), &got); err != nil {
				t.Fatal(err)
			}
			if warnings != "" {
				t.Errorf("user-level JSON leaked diagnostics: %s", warnings)
			}
			if !slices.Equal(preview.Warnings, got.Warnings) || !slices.Equal(preview.Notes, got.Notes) {
				t.Errorf("user %s differs from sync: %+v vs %+v", mode, preview, got)
			}
			if len(got.Warnings) != 2 {
				t.Errorf("missing unsupported user-level agents: %+v", got.Warnings)
			}
			for _, warning := range got.Warnings {
				if !strings.Contains(warning.Suggestion, filepath.Join(source, "agnostic-ai.yaml")) || !strings.Contains(warning.Suggestion, "targets-exclude") {
					t.Errorf("user warning lacks source fix: %+v", warning)
				}
			}
			shared := 0
			_, plain, err := runUserAgentTest("--only", "claude,codex,cursor,amp,zed")
			if err != nil {
				t.Fatal(err)
			}
			for _, note := range got.Notes {
				if (note.Target == "amp" || note.Target == "zed" || note.Target == "codex") && (strings.HasPrefix(note.Message, "`argument-hint`") || strings.HasPrefix(note.Message, "`metadata`")) {
					shared++
					if !strings.Contains(note.Suggestion, "shared user") || !strings.Contains(note.Suggestion, "omit target overrides") {
						t.Errorf("shared skill guidance promises target overrides: %+v", note)
					}
				}
				if note.Suggestion != "" && !strings.Contains(plain, "fix: "+note.Suggestion) {
					t.Errorf("user-level JSON suggestion differs from plain: %+v\n%s", note, plain)
				}
			}
			if shared == 0 {
				t.Errorf("missing shared skill notes: %+v", got.Notes)
			}
		})
	}
}

func TestSyncJSON_PolicySuggestionsKeepTheRequiredAccess(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex, gemini]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\ndisable-model-invocation: false\n---\nDeploy.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "writer.md"), "---\nname: writer\nreadonly: false\nx-codex:\n  sandbox_mode: workspace-write\n---\nWrite code.\n")
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	captureNotes(t)

	out := runSyncJSONDrops(t)
	wanted := map[string]string{
		"disable-model-invocation": "if manual-only invocation is required",
		"readonly":                 "if read-only access is required",
		"sandbox_mode":             "set the required `sandbox_mode`",
	}
	for field, condition := range wanted {
		found := false
		for _, note := range out.Notes {
			if !strings.HasPrefix(note.Message, "`"+field+"`") {
				continue
			}
			found = true
			if note.Count != 1 || !strings.Contains(note.Suggestion, condition) {
				t.Errorf("%s prescribes an unrequested restriction or changed count: %+v", field, note)
			}
			if field == "sandbox_mode" && (!strings.Contains(note.Suggestion, "if read-only access is required") || !strings.Contains(note.Suggestion, "then set `x-codex: {sandbox_mode: null}`")) {
				t.Errorf("sandbox suggestion must keep read-only conditional and omission after verification: %+v", note)
			}
		}
		if !found {
			t.Errorf("missing %s note for nonrestrictive field: %+v", field, out.Notes)
		}
	}
}

func TestSyncUser_UnsupportedAgentFixNamesLocalTargetOverride(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	localConfig := filepath.Join(source, "local", "agnostic-ai.yaml")
	writeFile(t, localConfig, "targets: [amp]\n")
	writeFile(t, filepath.Join(source, "agents", "reviewer.md"), "---\nname: reviewer\n---\nReview.\n")
	_, warnings, err := runUserAgentTest()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnings, "amp: user-level agents are unsupported") || !strings.Contains(warnings, localConfig) {
		t.Errorf("unsupported user-level agent fix must name overriding target config: %s", warnings)
	}
}

func TestSyncJSON_MetadataFixNamesEveryTargetThatKeepsIt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, opencode, gemini]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\nmetadata:\n  owner: team\n---\nDeploy.\n")
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	captureNotes(t)

	out := runSyncJSONDrops(t)
	found := false
	for _, note := range out.Notes {
		if !strings.HasPrefix(note.Message, "`metadata`") {
			continue
		}
		found = true
		for _, override := range []string{"`x-claude`", "`x-cursor`", "`x-opencode`"} {
			if !strings.Contains(note.Suggestion, override) {
				t.Errorf("metadata fix lacks %s: %+v", override, note)
			}
		}
		if strings.Contains(note.Suggestion, "`x-gemini`") {
			t.Errorf("metadata fix names a target that drops it: %+v", note)
		}
	}
	if !found {
		t.Fatalf("no metadata note: %+v", out.Notes)
	}
}

func TestSyncUser_SharedAndOwnSkillFoldersGetSeparateFixes(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "skills", "deploy.md"), "---\nname: deploy\nmetadata:\n  owner: team\n---\nDeploy.\n")
	_, warnings, err := runUserAgentTest("--only", "codex,gemini", "--plan")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(warnings, "\n")
	notes := 0
	for i, line := range lines {
		if !strings.Contains(line, "note: `metadata`") {
			continue
		}
		notes++
		if i+1 >= len(lines) || !strings.Contains(lines[i+1], "fix:") || (i+2 < len(lines) && strings.Contains(lines[i+2], "fix:")) {
			t.Errorf("want exactly one fix under each metadata note:\n%s", warnings)
		}
	}
	if notes != 2 {
		t.Errorf("want separate metadata notes for shared and own skill folders:\n%s", warnings)
	}
}

func TestSyncUserJSON_FailureStillPrintsWarningsAndNotes(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "rules", "tone.md"), "---\nname: tone\n---\nBe brief.\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "hand edit\n")
	writeFile(t, filepath.Join(source, "agents", "reviewer.md"), "---\nname: reviewer\n---\nReview.\n")
	writeFile(t, filepath.Join(source, "skills", "deploy.md"), "---\nname: deploy\nmetadata:\n  owner: team\n---\nDeploy.\n")
	out, warnings, err := runUserAgentTest("--only", "claude,amp", "--json")
	if err == nil || !strings.Contains(err.Error(), "edited since the last user-level sync") {
		t.Fatalf("want hand-edit failure, got %v\n%s", err, out)
	}
	for _, want := range []string{"amp: user-level agents are unsupported", "note: `metadata`", "fix:"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("failed user-level JSON run lost %q:\n%s", want, warnings)
		}
	}
}

func TestSyncUserJSON_UnsupportedMCPLandsInWarnings(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "srv.yaml"), "command: npx\nargs: [srv]\n")
	out, warnings, err := runUserAgentTest("--only", "claude,amp", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if warnings != "" {
		t.Errorf("user-level JSON leaked diagnostics: %s", warnings)
	}
	var got syncJSONDrops
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	want := dropJSON{Target: "amp", Kind: "mcp", Count: 1, Message: "user-level MCP servers are unsupported; skipping srv"}
	if !slices.Contains(got.Warnings, want) {
		t.Errorf("warnings = %+v, want %+v", got.Warnings, want)
	}
}
