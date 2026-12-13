package approvals_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/approvals"
)

func TestRoutes_OneRowPerTarget(t *testing.T) {
	var targets []string
	for _, r := range approvals.Routes() {
		if slices.Contains(targets, r.Target) {
			t.Errorf("%s has more than one row", r.Target)
		}
		targets = append(targets, r.Target)
	}
	if want := adapters.Names(); !slices.Equal(targets, want) {
		t.Errorf("route targets = %v, want every adapter %v", targets, want)
	}
}

func TestRoutes_RowsNameMechanismOrReason(t *testing.T) {
	for _, r := range approvals.Routes() {
		for mode, m := range map[string]*approvals.Mechanism{"yolo": r.Yolo, "review": r.Review} {
			if m == nil {
				if r.Reason == "" {
					t.Errorf("%s %s: no route and no fallback reason", r.Target, mode)
				}
				continue
			}
			if m.Name == "" || !strings.HasPrefix(m.File, "~/") || (!strings.HasPrefix(m.Evidence, "https://") && !strings.HasPrefix(m.Evidence, "legacy ")) {
				t.Errorf("%s %s: route %+v needs a mechanism, a user-level file and an evidence URL or a legacy note", r.Target, mode, *m)
			}
		}
	}
}

func TestRoutes_CursorReviewLinksNoPageThatDocumentsAnotherKey(t *testing.T) {
	m := approvals.RouteFor("cursor").Review
	if m == nil {
		t.Fatal("cursor has no review route")
	}
	if strings.Contains(m.Evidence, "http") || !strings.HasPrefix(m.Evidence, "legacy cursor-agent, last checked 2026.12.04") {
		t.Errorf("cursor evidence = %q, want a legacy cursor-agent note with no link", m.Evidence)
	}
}

func TestRoutes_ClaudeAndCodexHaveTheHook(t *testing.T) {
	for _, target := range []string{"claude", "codex"} {
		r := approvals.RouteFor(target)
		if m := r.Mechanism("yolo", "darwin"); m == nil || m.Name != approvals.MechanismPermissionHook {
			t.Errorf("%s yolo = %+v, want the permission hook", target, m)
		}
		if m := r.Mechanism("review", "linux"); m == nil || !strings.Contains(m.Name, "auto") && !strings.Contains(m.Name, "Auto") {
			t.Errorf("%s review = %+v, want the native reviewer", target, m)
		}
	}
}

func TestRoutes_WindowsFallsBackForTheHook(t *testing.T) {
	for _, r := range approvals.Routes() {
		if r.Mechanism("yolo", "windows") != nil {
			t.Errorf("%s yolo has a route on Windows", r.Target)
		}
		if r.Yolo != nil && r.FallbackReason("yolo", "windows") != approvals.WindowsReason {
			t.Errorf("%s yolo on Windows = %q, want %q", r.Target, r.FallbackReason("yolo", "windows"), approvals.WindowsReason)
		}
		if r.Review != nil && r.Mechanism("review", "windows") != r.Review {
			t.Errorf("%s review: a native reviewer key works on Windows too", r.Target)
		}
	}
}

func TestRoutes_AskHasNoReason(t *testing.T) {
	if got := approvals.RouteFor("copilot").FallbackReason("ask", "linux"); got != "" {
		t.Errorf("ask fallback reason = %q, want none", got)
	}
	if got := approvals.RouteFor("nope"); got.Mechanism("yolo", "linux") != nil || got.Reason == "" {
		t.Errorf("unknown target route = %+v, want a fallback", got)
	}
}

func TestRoutes_EditsRequiresNativeEditPayloads(t *testing.T) {
	for _, r := range approvals.Routes() {
		for _, platform := range []string{"darwin", "linux", "windows"} {
			want := platform != "windows" && (r.Target == "claude" || r.Target == "codex")
			route := r.Mechanism("edits", platform)
			reason := r.FallbackReason("edits", platform)
			if want && (route == nil || route.Name != approvals.MechanismPermissionHook || reason != "") || !want && (route != nil || reason == "") {
				t.Errorf("%s %s edits: route %+v, reason %q, want hook %t", r.Target, platform, route, reason, want)
			}
		}
	}
}
