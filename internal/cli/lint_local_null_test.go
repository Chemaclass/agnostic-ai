package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestLint_WarnsWhenLocalNullClearsSharedSettings(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    config:\n      sandbox: read-only\ngitignore:\n  enabled: true\n")
	writeFile(t, "agnostic-ai.local.yaml", "outputs:\n  codex:\n    config:\ngitignore:\n")
	report, _, err := runLintJSON(t)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, finding := range report.Findings {
		if finding.Code == "LINT055" && finding.Path == "agnostic-ai.local.yaml" {
			for _, key := range []string{"outputs.codex.config", "gitignore"} {
				if strings.Contains(finding.Message, key) {
					found[key] = true
				}
			}
		}
	}
	if !found["outputs.codex.config"] || !found["gitignore"] {
		t.Errorf("missing local null warnings: %+v", report.Findings)
	}
	if _, _, err := runLintJSON(t, "--strict"); err == nil {
		t.Error("strict lint accepted null overrides")
	}
	if err := os.Remove(filepath.Join(dir, "agnostic-ai.local.yaml")); err != nil {
		t.Fatal(err)
	}
	report, _, err = runLintJSON(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range report.Findings {
		if finding.Code == "LINT055" {
			t.Errorf("warning without local file: %+v", finding)
		}
	}
}

func TestLint_LocalNullMessageFollowsSharedValueKind(t *testing.T) {
	cases := []struct {
		name, base, local string
		want, wantNot     string
	}{
		{"group", "outputs:\n  codex:\n    config:\n      sandbox: read-only\n", "outputs:\n", "ignored", "replaces"},
		{"list", "gitignore:\n  commit: [claude:instructions]\n", "gitignore:\n  commit:\n", "replaces the shared value", "ignored"},
		{"single value", "gitignore:\n  enabled: true\n", "gitignore:\n  enabled:\n", "replaces the shared value", "ignored"},
		{"model tier", "models:\n  fast: {codex: gpt-5}\n", "models:\n  fast:\n", "fails to load", "or write {}"},
		{"null in base too", "gitignore:\n  commit:\n", "gitignore:\n  commit:\n", "", "LINT055"},
		{"targets over the defaults", "", "targets:\n", "replaces the default targets", "ignored"},
		{"key inside a local model tier", "models:\n  fast: {codex: gpt-5, effort: high}\n", "models:\n  fast: {codex: gpt-5, effort: }\n", "", "LINT055"},
		{"model tier with a dot in its name", "models:\n  \"a.b\": {codex: gpt-5, effort: high}\n", "models:\n  \"a.b\": {codex: gpt-5, effort: }\n", "", "LINT055"},
		{"empty shared group", "outputs: {}\n", "outputs:\n", "", "LINT055"},
		{"requires clears the check", "requires: \">=99.0.0\"\n", "requires:\n", "", "LINT055"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			header := "version: 1\ntargets: [codex]\n"
			if tc.name == "targets over the defaults" {
				header = "version: 1\n"
			}
			writeFile(t, "agnostic-ai.yaml", header+tc.base)
			writeFile(t, "agnostic-ai.local.yaml", tc.local)
			var messages []string
			report, _, _ := runLintJSON(t)
			for _, finding := range report.Findings {
				if finding.Code == "LINT055" {
					messages = append(messages, finding.Message)
				}
			}
			joined := strings.Join(messages, "\n")
			if tc.want == "" && len(messages) > 0 {
				t.Fatalf("unexpected warning: %s", joined)
			}
			if tc.want != "" && !strings.Contains(joined, tc.want) {
				t.Errorf("want %q in %q", tc.want, joined)
			}
			if tc.wantNot != "" && strings.Contains(joined, tc.wantNot) {
				t.Errorf("did not want %q in %q", tc.wantNot, joined)
			}
		})
	}
}

func TestLint_LocalNullReadsLegacyBaseConfig(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic.config.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  commit: [codex:instructions]\n")
	writeFile(t, "agnostic-ai.local.yaml", "gitignore:\n  commit:\n")
	report, _, _ := runLintJSON(t)
	for _, finding := range report.Findings {
		if finding.Code == "LINT055" {
			return
		}
	}
	t.Errorf("no LINT055 for legacy base: %+v", report.Findings)
}

func TestLint_WarnsWhenTheLocalConfigListsOutsideFolders(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	home := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", home)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, "agnostic-ai.local.yaml", "sync:\n  allow-outside-folders: [../shared]\n")

	report, _, err := runLintJSON(t)
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, finding := range report.Findings {
		if finding.Code == "LINT072" && finding.Path == "agnostic-ai.local.yaml" {
			messages = append(messages, finding.Message)
		}
	}
	if len(messages) != 1 || !strings.Contains(messages[0], filepath.Join(home, "agnostic-ai.yaml")) {
		t.Errorf("want one LINT072 naming the user-level file, got %q", messages)
	}

	writeFile(t, "agnostic-ai.local.yaml", "targets: [codex]\n")
	report, _, err = runLintJSON(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range report.Findings {
		if finding.Code == "LINT072" {
			t.Errorf("LINT072 without the key: %+v", finding)
		}
	}
}
