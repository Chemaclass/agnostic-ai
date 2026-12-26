package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func approvalsUserHome(t *testing.T) string {
	t.Helper()
	home := filepath.Dir(approvalsHome(t, ""))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	for _, g := range userTargets {
		if g.rootEnv != "" {
			t.Setenv(g.rootEnv, "")
		}
	}
	return home
}

func TestApprovalsStatus_NamesTheNativeReviewers(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [claude, codex]\napprovals:\n  mode: review\n")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "approvals_reviewer = \"auto_review\"\n")
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"permissions": {"defaultMode": "auto"}}`)

	got := a.statusJSON()

	claude, codex := toolStatus(t, got, "claude"), toolStatus(t, got, "codex")
	if claude.Effective != config.ApprovalsReview || claude.Route != "Claude Code auto mode" || len(claude.Notes) != 0 {
		t.Errorf("claude: %+v", claude)
	}
	if codex.Effective != config.ApprovalsReview || codex.Route != "Codex Auto-review" || len(codex.Notes) != 0 {
		t.Errorf("codex: %+v", codex)
	}
}

func TestApprovalsStatus_ClaudeReviewerUsesRunDirectory(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "targets: [claude]\napprovals:\n  mode: review\n")
	a.env["CLAUDE_CONFIG_DIR"] = "custom-claude"
	writeFile(t, filepath.Join(a.dir, "custom-claude", "settings.json"), `{"permissions":{"disableAutoMode":"disable"}}`)

	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsAsk || !strings.Contains(claude.Reason, "disableAutoMode") {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovalsStatus_ClaudeReviewerReadsRelativeToSymlinkTarget(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "targets: [claude]\napprovals:\n  mode: review\n")
	target := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	a.dir = filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(target, a.dir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	a.env["CLAUDE_CONFIG_DIR"] = filepath.Join("..", "custom-claude")
	writeFile(t, filepath.Join(filepath.Dir(target), "custom-claude", "settings.json"), `{"permissions":{"disableAutoMode":"disable"}}`)

	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsAsk || !strings.Contains(claude.Reason, "disableAutoMode") {
		t.Errorf("claude: %+v", claude)
	}
}

func TestApprovalsStatus_ReviewerKeyMissingAsksForSync(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\napprovals:\n  tools:\n    codex: review\n")

	codex := toolStatus(t, a.statusJSON(), "codex")

	if len(codex.Notes) != 1 || !strings.Contains(codex.Notes[0], "approvals_reviewer") || !strings.Contains(codex.Notes[0], "sync --scope user") {
		t.Errorf("codex notes: %q", codex.Notes)
	}
}

func TestApprovalsStatus_CodexApprovalPolicyNeverStopsTheReviewer(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\napprovals:\n  tools:\n    codex: review\n")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "approval_policy = \"never\"\napprovals_reviewer = \"auto_review\"\n")

	codex := toolStatus(t, a.statusJSON(), "codex")

	if len(codex.Notes) != 1 || !strings.Contains(codex.Notes[0], `approval_policy = "never"`) {
		t.Errorf("codex notes: %q", codex.Notes)
	}
	out, err := a.status(false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `approval_policy = "never"`) {
		t.Errorf("text status hides the policy note:\n%s", out)
	}
}

func TestApprovalsStatus_ReviewerStaysOnWhereTheModeAsks(t *testing.T) {
	_, source := userAgentTestHome(t)
	t.Setenv(config.EnvApprovals, "")
	dir := t.TempDir()
	writeHomeApprovals(t, source, "targets: [claude, codex]\napprovals:\n  mode: review\n  projects:\n    "+filepath.ToSlash(dir)+": ask\n")
	if _, warnings, err := runUserAgentTest(); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	t.Chdir(dir)

	got := approvalsStatusJSON(t)

	for _, tool := range []string{"claude", "codex"} {
		s := toolStatus(t, got, tool)
		if s.Effective != config.ApprovalsAsk || len(s.Notes) != 1 || !strings.Contains(s.Notes[0], "stays on here") {
			t.Errorf("%s: %+v", tool, s)
		}
	}
}

func TestApprovalsStatus_HandSetClaudeAutoIsNotFlaggedUnderAsk(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [claude]\n")
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"permissions": {"defaultMode": "auto"}}`)

	claude := toolStatus(t, a.statusJSON(), "claude")

	if len(claude.Notes) != 0 {
		t.Errorf("claude notes: %q", claude.Notes)
	}
}

func TestApprovalsStatus_HandSetCodexReviewerIsNamedAsOutside(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\n")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "approvals_reviewer = \"auto_review\"\n")

	codex := toolStatus(t, a.statusJSON(), "codex")

	if len(codex.Notes) != 1 || !strings.Contains(codex.Notes[0], "outside agnostic-ai") || strings.Contains(codex.Notes[0], "sync --scope user") {
		t.Errorf("codex notes: %q", codex.Notes)
	}
}

func TestApprovalsStatus_ReviewWithTheKeyOffIsAsk(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\napprovals:\n  mode: review\n")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "approvals_reviewer = \"user\"\n")

	codex := toolStatus(t, a.statusJSON(), "codex")

	if codex.Mode != config.ApprovalsReview || codex.Effective != config.ApprovalsAsk || len(codex.Notes) != 1 {
		t.Errorf("codex: %+v", codex)
	}
}

// writeCodexReviewerOn turns Codex Auto-review on in the user config of
// the home that holds source.
func writeCodexReviewerOn(t *testing.T, source string) {
	t.Helper()
	writeFile(t, filepath.Join(filepath.Dir(source), ".codex", "config.toml"), "approvals_reviewer = \"auto_review\"\n")
}

// Claude Code 2.1.283 and later start in auto mode when no settings file
// sets permissions.defaultMode, so an unset key is the reviewer on.
func TestApprovalsStatus_ClaudeAutoModeIsItsOwnDefault(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [claude]\napprovals:\n  mode: ask\n")

	claude := toolStatus(t, a.statusJSON(), "claude")
	if len(claude.Notes) != 0 {
		t.Errorf("claude notes with no ~/.claude folder: %q", claude.Notes)
	}

	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"model": "opus"}`)
	claude = toolStatus(t, a.statusJSON(), "claude")
	if len(claude.Notes) != 1 || !strings.Contains(claude.Notes[0], "2.1.283") || !strings.Contains(claude.Notes[0], `run sync --scope user to write "default"`) {
		t.Errorf("claude notes under ask: %q", claude.Notes)
	}

	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [claude]\napprovals:\n  mode: review\n")
	claude = toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsReview || claude.Route != "Claude Code auto mode" {
		t.Errorf("an unset key reads as off under review: %+v", claude)
	}
	if len(claude.Notes) != 1 || !strings.Contains(claude.Notes[0], "2.1.283") || !strings.Contains(claude.Notes[0], "sync --scope user") {
		t.Errorf("claude notes under review: %q", claude.Notes)
	}
}

func TestApprovalsStatus_ClaudeDisableAutoModeStopsTheReviewer(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [claude]\napprovals:\n  mode: review\n")
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"permissions": {"disableAutoMode": "disable"}}`)

	claude := toolStatus(t, a.statusJSON(), "claude")
	if claude.Effective != config.ApprovalsAsk || !slices.ContainsFunc(claude.Notes, func(note string) bool { return strings.Contains(note, "permissions.disableAutoMode") }) {
		t.Errorf("claude with auto mode disabled and no key: %+v", claude)
	}

	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"permissions": {"defaultMode": "auto", "disableAutoMode": "disable"}}`)
	claude = toolStatus(t, a.statusJSON(), "claude")
	if len(claude.Notes) != 1 || !strings.Contains(claude.Notes[0], "permissions.disableAutoMode") || !strings.Contains(claude.Notes[0], "Manual") {
		t.Errorf("claude notes with auto mode disabled: %q", claude.Notes)
	}
	// A sync writes "auto" beside the switch, which still keeps auto mode
	// off, so the verdict must not change, and no sync can fix it.
	if claude.Effective != config.ApprovalsAsk || !strings.Contains(claude.Reason, "permissions.disableAutoMode") {
		t.Errorf("claude with auto written and auto mode disabled: %+v", claude)
	}
	if slices.ContainsFunc(syncFixedReasons, func(reason string) bool { return strings.HasPrefix(claude.Reason, reason) }) {
		t.Errorf("reason %q offers a sync that cannot fix it", claude.Reason)
	}
}

// A value that keeps the reviewer from running makes every tool ask,
// whatever the reviewer key holds.
func TestApprovalsStatus_OffValueMakesReviewAsk(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\napprovals:\n  mode: review\n")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "approval_policy = \"never\"\napprovals_reviewer = \"auto_review\"\n")

	codex := toolStatus(t, a.statusJSON(), "codex")
	if codex.Effective != config.ApprovalsAsk || !strings.Contains(codex.Reason, "approval_policy") || len(codex.Notes) != 1 {
		t.Errorf("codex: %+v", codex)
	}
}

func TestApprovalsStatus_CodexAutoReviewIsItsDefaultInTrustedProjects(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"ask", "edits", "yolo"} {
		a := newApprovalsRun(t, "")
		home := a.home
		writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\napprovals:\n  mode: "+mode+"\n")
		writeFile(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-5.2\"\n")

		codex := toolStatus(t, a.statusJSON(), "codex")

		if !slices.ContainsFunc(codex.Notes, func(note string) bool {
			return strings.Contains(note, "by default in trusted projects with Codex 0.180.0 or later") &&
				strings.Contains(note, "approvals_reviewer") && strings.Contains(note, `run sync --scope user to write "user"`)
		}) {
			t.Errorf("codex notes under %s: %q", mode, codex.Notes)
		}
	}
}

func TestApprovalsStatus_CodexReviewStaysAskWithTheKeyUnset(t *testing.T) {
	t.Parallel()
	a := newApprovalsRun(t, "")
	home := a.home
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [codex]\napprovals:\n  mode: review\n")

	codex := toolStatus(t, a.statusJSON(), "codex")

	if codex.Effective != config.ApprovalsAsk || len(codex.Notes) != 1 || !strings.Contains(codex.Notes[0], `write "auto_review"`) ||
		!strings.Contains(codex.Notes[0], "on only in trusted projects with Codex 0.180.0 or later") {
		t.Errorf("codex: %+v", codex)
	}

	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "approval_policy = \"never\"\n")
	codex = toolStatus(t, a.statusJSON(), "codex")
	if len(codex.Notes) == 0 || !strings.Contains(codex.Notes[0], "is off") {
		t.Errorf("codex with approval_policy never: %q", codex.Notes)
	}
}
