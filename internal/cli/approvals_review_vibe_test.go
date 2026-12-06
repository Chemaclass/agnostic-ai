package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func vibeReviewHome(t *testing.T) (home, source string) {
	t.Helper()
	home, source = userAgentTestHome(t)
	t.Setenv(config.EnvApprovals, "")
	t.Setenv("VIBE_DEFAULT_APPROVAL_POLICY", "")
	t.Setenv("VIBE_DEFAULT_AGENT", "")
	writeHomeApprovals(t, source, "approvals:\n  tools:\n    vibe: review\n")
	return home, source
}

func TestSyncUser_ApprovalsReviewWritesVibeApprovalPolicy(t *testing.T) {
	home, _ := vibeReviewHome(t)
	path := filepath.Join(home, ".vibe", "config.toml")

	if _, warnings, err := runUserAgentTest("--only", "vibe"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}

	if have, ok := reviewerKey(t, path, "toml", "default_approval_policy"); !ok || have != "smart-approve" {
		t.Errorf("default_approval_policy = %v", have)
	}
	if have, ok := reviewerKey(t, path, "toml", "default_agent"); ok {
		t.Errorf("sync wrote default_agent = %v", have)
	}
}

func TestSyncUser_ApprovalsReviewLeavesAnotherVibePolicy(t *testing.T) {
	home, _ := vibeReviewHome(t)
	path := filepath.Join(home, ".vibe", "config.toml")
	original := "default_approval_policy = \"ask\"\n"
	writeFile(t, path, original)

	_, warnings, err := runUserAgentTest("--only", "vibe")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}

	if got := readFile(t, path); got != original {
		t.Errorf("config.toml:\n%s", got)
	}
	if !strings.Contains(warnings, "default_approval_policy") {
		t.Errorf("no warning:\n%s", warnings)
	}
	vibe := toolStatus(t, approvalsStatusJSON(t), "vibe")
	if vibe.Effective == config.ApprovalsReview {
		t.Errorf("status claims review is on: %+v", vibe)
	}
}

func TestSyncUser_ApprovalsReviewKeepsAHandSetVibeAgentPolicy(t *testing.T) {
	home, _ := vibeReviewHome(t)
	path := filepath.Join(home, ".vibe", "config.toml")
	original := "default_agent = \"smart-approve\"\n"
	writeFile(t, path, original)

	_, warnings, err := runUserAgentTest("--only", "vibe")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}

	if got := readFile(t, path); got != original {
		t.Errorf("config.toml:\n%s", got)
	}
	if strings.Contains(warnings, "warning") {
		t.Errorf("warning for a value that already means review:\n%s", warnings)
	}
	vibe := toolStatus(t, approvalsStatusJSON(t), "vibe")
	if vibe.Effective != config.ApprovalsReview {
		t.Errorf("status: %+v", vibe)
	}
}

func TestSyncUser_ApprovalsReviewMovesTheVibeKeyAnEarlierSyncWrote(t *testing.T) {
	home, _ := vibeReviewHome(t)
	path := filepath.Join(home, ".vibe", "config.toml")
	current := nativeReviewers["vibe"]
	t.Cleanup(func() { nativeReviewers["vibe"] = current })
	earlier := current
	earlier.key, earlier.legacyKey = "default_agent", ""
	nativeReviewers["vibe"] = earlier
	if _, warnings, err := runUserAgentTest("--only", "vibe"); err != nil {
		t.Fatalf("earlier sync: %v\n%s", err, warnings)
	}
	if have, _ := reviewerKey(t, path, "toml", "default_agent"); have != "smart-approve" {
		t.Fatalf("setup: default_agent = %v", have)
	}
	nativeReviewers["vibe"] = current

	if _, warnings, err := runUserAgentTest("--only", "vibe"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}

	if have, _ := reviewerKey(t, path, "toml", "default_approval_policy"); have != "smart-approve" {
		t.Errorf("default_approval_policy = %v", have)
	}
	if have, ok := reviewerKey(t, path, "toml", "default_agent"); ok {
		t.Errorf("default_agent = %v is still there", have)
	}
}

func TestApprovalsStatus_VibeNamesItsOverrides(t *testing.T) {
	home := approvalsUserHome(t)
	t.Setenv("VIBE_DEFAULT_APPROVAL_POLICY", "")
	t.Setenv("VIBE_DEFAULT_AGENT", "")
	writeHomeApprovals(t, filepath.Join(home, ".agnostic-ai"), "targets: [vibe]\napprovals:\n  mode: review\n")
	writeFile(t, filepath.Join(home, ".vibe", "config.toml"), "default_approval_policy = \"smart-approve\"\n")

	vibe := toolStatus(t, approvalsStatusJSON(t), "vibe")
	notes := strings.Join(vibe.Notes, "\n")
	for _, want := range []string{"VIBE_DEFAULT_APPROVAL_POLICY", "--approval-policy"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %s: %q", want, vibe.Notes)
		}
	}

	t.Setenv("VIBE_DEFAULT_APPROVAL_POLICY", "ask")
	vibe = toolStatus(t, approvalsStatusJSON(t), "vibe")
	if !strings.Contains(strings.Join(vibe.Notes, "\n"), "VIBE_DEFAULT_APPROVAL_POLICY is set") {
		t.Errorf("notes lack the set variable: %q", vibe.Notes)
	}
}
