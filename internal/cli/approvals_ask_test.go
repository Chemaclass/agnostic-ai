package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
)

func TestSyncUser_ExplicitAskWritesTheShowPromptsValue(t *testing.T) {
	for _, c := range []struct{ tool, block string }{
		{"claude", "approvals:\n  mode: ask\n"},
		{"qwen", "approvals:\n  tools:\n    qwen: ask\n"},
	} {
		t.Run(c.tool, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			t.Setenv(config.EnvApprovals, "")
			reviewer := nativeReviewers[c.tool]
			g := userTargets[c.tool]
			path := g.path(home, g.settings.path)
			writeHomeApprovals(t, source, c.block)

			if _, warnings, err := runUserAgentTest("--only", c.tool); err != nil {
				t.Fatalf("sync: %v\n%s", err, warnings)
			}

			if have, ok := reviewerKey(t, path, g.settings.format, reviewer.key); !ok || !jsonvalue.SameSetting(have, reviewer.askValue) {
				t.Errorf("%s = %v, want %v", reviewer.key, have, reviewer.askValue)
			}
			if s := toolStatus(t, approvalsStatusJSON(t), c.tool); len(s.Notes) != 0 {
				t.Errorf("notes: %q", s.Notes)
			}

			writeHomeApprovals(t, source, strings.Replace(c.block, "ask", "edits", 1))
			if _, warnings, err := runUserAgentTest("--only", c.tool); err != nil {
				t.Fatalf("edits sync: %v\n%s", err, warnings)
			}
			if have, ok := reviewerKey(t, path, g.settings.format, reviewer.key); !ok || !jsonvalue.SameSetting(have, reviewer.askValue) {
				t.Errorf("edits removed the manual prompt mode: %v", have)
			}

			writeHomeApprovals(t, source, "")
			if _, warnings, err := runUserAgentTest("--only", c.tool); err != nil {
				t.Fatalf("sync without approvals: %v\n%s", err, warnings)
			}
			if have, ok := reviewerKey(t, path, g.settings.format, reviewer.key); ok {
				t.Errorf("removing ask left %s = %v", reviewer.key, have)
			}
		})
	}
}

func TestSyncUser_NoApprovalsBlockWritesNoShowPromptsValue(t *testing.T) {
	for _, tool := range []string{"claude", "qwen"} {
		home, _ := userAgentTestHome(t)
		t.Setenv(config.EnvApprovals, "")
		g := userTargets[tool]
		if _, warnings, err := runUserAgentTest("--only", tool); err != nil {
			t.Fatalf("sync: %v\n%s", err, warnings)
		}
		if have, ok := reviewerKey(t, g.path(home, g.settings.path), g.settings.format, nativeReviewers[tool].key); ok {
			t.Errorf("%s: wrote %v with no approvals block", tool, have)
		}
	}
}

func TestSyncUser_ReviewThenAskSwitchesTheOwnedKey(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv(config.EnvApprovals, "")
	path := filepath.Join(home, ".claude", "settings.json")
	writeHomeApprovals(t, source, "approvals:\n  mode: review\n")
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("review sync: %v\n%s", err, warnings)
	}
	if have, _ := reviewerKey(t, path, "json", "permissions.defaultMode"); have != "auto" {
		t.Fatalf("setup: defaultMode = %v", have)
	}

	writeHomeApprovals(t, source, "approvals:\n  mode: ask\n")
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("ask sync: %v\n%s", err, warnings)
	}

	if have, _ := reviewerKey(t, path, "json", "permissions.defaultMode"); have != "default" {
		t.Errorf("defaultMode = %v", have)
	}
}

func TestSyncUser_ExplicitAskLeavesAHandSetMode(t *testing.T) {
	home, source := userAgentTestHome(t)
	t.Setenv(config.EnvApprovals, "")
	path := filepath.Join(home, ".claude", "settings.json")
	original := "{\n  \"permissions\": {\n    \"defaultMode\": \"auto\"\n  }\n}\n"
	writeFile(t, path, original)
	writeHomeApprovals(t, source, "approvals:\n  mode: ask\n")

	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}

	if got := readFile(t, path); !strings.Contains(got, `"auto"`) {
		t.Errorf("settings.json:\n%s", got)
	}
}
