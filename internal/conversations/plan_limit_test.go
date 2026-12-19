package conversations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func codexLimitLine(at string, used float64, window int64, resets time.Time) obj {
	window5h := obj{"used_percent": used, "window_minutes": window, "resets_at": resets.Unix()}
	week := obj{"used_percent": 3.0, "window_minutes": 10080, "resets_at": resets.Add(72 * time.Hour).Unix()}
	return obj{"timestamp": at, "type": "event_msg", "payload": obj{"type": "token_count", "info": nil,
		"rate_limits": obj{"limit_id": "codex", "primary": window5h, "secondary": week, "plan_type": "plus"}}}
}

func TestFillTokens_GivesTheNewestPlanLimitShareCodexRecorded(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	scanner, _ := codexTokenScanner(t, tokenNow.Add(-48*time.Hour),
		codexLimitLine(beforeMidnight, 80, 10080, resets),
		codexTotalLine(afterMidnight, 500, 200, 50),
		codexLimitLine(todayStamp, 42.5, 300, resets),
	)

	view := filledView(t, scanner, ScanOptions{})

	want := PlanLimit{Tool: ToolCodex, UsedPercent: 42.5, WindowMinutes: 300,
		ResetsAt: resets.UTC().Format(time.RFC3339), RecordedAt: "2026-12-08T07:00:00Z"}
	if view.PlanLimit == nil || *view.PlanLimit != want {
		t.Errorf("plan limit = %s, want %+v", asJSON(t, view.PlanLimit), want)
	}
	wantTokens(t, "tokens beside the plan limit", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 300, CacheRead: 200, Output: 50})
}

func TestFillTokens_GivesNoPlanLimitOnceItsWindowReset(t *testing.T) {
	scanner, _ := codexTokenScanner(t, tokenNow.Add(-48*time.Hour),
		codexLimitLine(todayStamp, 42.5, 300, tokenNow.Add(-time.Minute)),
	)

	if view := filledView(t, scanner, ScanOptions{}); view.PlanLimit != nil {
		t.Errorf("a share from a window that reset shows: %s", asJSON(t, view.PlanLimit))
	}
}

func TestFillTokens_GivesNoPlanLimitWithoutARateLimitRecord(t *testing.T) {
	noPrimary := obj{"timestamp": todayStamp, "type": "event_msg", "payload": obj{"type": "token_count", "info": nil,
		"rate_limits": obj{"limit_id": "codex", "primary": nil}}}
	scanner, _ := codexTokenScanner(t, tokenNow.Add(-48*time.Hour),
		obj{"timestamp": afterMidnight, "type": "event_msg", "payload": obj{"type": "token_count", "info": nil, "rate_limits": nil}},
		noPrimary,
		codexTotalLine(todayStamp, 500, 200, 50),
	)

	if view := filledView(t, scanner, ScanOptions{}); view.PlanLimit != nil {
		t.Errorf("plan limit = %s, want none", asJSON(t, view.PlanLimit))
	}
}

func TestFillTokens_KeepsThePlanLimitOfARolloutReadEarlier(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	scanner, _ := codexTokenScanner(t, tokenNow.Add(-48*time.Hour),
		codexLimitLine(todayStamp, 42.5, 300, resets),
	)
	filledView(t, scanner, ScanOptions{})

	if view := filledView(t, scanner, ScanOptions{}); view.PlanLimit == nil || view.PlanLimit.UsedPercent != 42.5 {
		t.Errorf("plan limit on a refresh with nothing appended = %s", asJSON(t, view.PlanLimit))
	}
}

func writeUnlistedRollout(t *testing.T, stores Stores, day, id string, events ...any) string {
	t.Helper()
	path := filepath.Join(stores.CodexDir, "sessions", "2026", "12", day, "rollout-"+id+".jsonl")
	write(t, path, lines(append([]any{obj{"timestamp": beforeMidnight, "type": "session_meta", "payload": obj{"id": id, "originator": "codex_exec"}}}, events...)...))
	return path
}

func TestFillTokens_GivesThePlanLimitOfARunTheListLeavesOut(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	scanner, stores := tokenScanner(t, noSQLite)
	writeUnlistedRollout(t, stores, "07", "66666666-6666-4666-8666-666666666666", codexLimitLine(afterMidnight, 12, 300, resets))

	view := filledView(t, scanner, ScanOptions{})
	if view.PlanLimit == nil || view.PlanLimit.UsedPercent != 12 || view.PlanLimit.RecordedAt != "2026-12-07T22:00:01Z" {
		t.Fatalf("plan limit of yesterday's folder = %s", asJSON(t, view.PlanLimit))
	}

	newer := writeUnlistedRollout(t, stores, "08", "77777777-7777-4777-8777-777777777777", codexLimitLine(afterMidnight, 20, 300, resets))
	appendLines(t, newer, codexLimitLine(todayStamp, 30, 300, resets))
	if view := filledView(t, scanner, ScanOptions{}); view.PlanLimit == nil || view.PlanLimit.UsedPercent != 30 {
		t.Errorf("plan limit after a newer run = %s, want the newest file's last reading", asJSON(t, view.PlanLimit))
	}
}

func TestFillTokens_GivesTheNewerOfAListedAndAnUnlistedReading(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	scanner, stores := codexTokenScanner(t, tokenNow.Add(-48*time.Hour), codexLimitLine(todayStamp, 42.5, 300, resets))
	unlisted := writeUnlistedRollout(t, stores, "07", "66666666-6666-4666-8666-666666666666", codexLimitLine(afterMidnight, 12, 300, resets))
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(unlisted, future, future); err != nil {
		t.Fatal(err)
	}

	if view := filledView(t, scanner, ScanOptions{}); view.PlanLimit == nil || view.PlanLimit.UsedPercent != 42.5 {
		t.Errorf("plan limit = %s, want the later recorded reading of the listed session", asJSON(t, view.PlanLimit))
	}
}

func TestTailPlan_SkipsTheLineCutByTheStartOfTheRead(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	_, stores := tokenScanner(t, noSQLite)
	path := writeUnlistedRollout(t, stores, "08", "88888888-8888-4888-8888-888888888888",
		codexLimitLine(afterMidnight, 12, 300, resets),
		obj{"timestamp": todayStamp, "type": "event_msg", "payload": obj{"type": "agent_message", "message": strings.Repeat("x", planTail)}},
		codexLimitLine(todayStamp, 30, 300, resets),
	)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if got := tailPlan(path, info.Size()); got.used != 30 {
		t.Errorf("tail reading = %+v, want the last line's 30%%", got)
	}
}

func TestFillTokens_FallsBackToAnEarlierRunWhenTheNewestHoldsNoReading(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	scanner, stores := tokenScanner(t, noSQLite)
	earlier := writeUnlistedRollout(t, stores, "08", "66666666-6666-4666-8666-666666666666", codexLimitLine(afterMidnight, 12, 300, resets))
	started := writeUnlistedRollout(t, stores, "08", "77777777-7777-4777-8777-777777777777")
	past, later := time.Now().Add(-time.Hour), time.Now()
	if err := os.Chtimes(earlier, past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(started, later, later); err != nil {
		t.Fatal(err)
	}

	if view := filledView(t, scanner, ScanOptions{}); view.PlanLimit == nil || view.PlanLimit.UsedPercent != 12 {
		t.Errorf("plan limit while the newest run has no token count yet = %s", asJSON(t, view.PlanLimit))
	}
}

func TestCodexLine_KeepsTheTokenTotalWhenTheRateLimitIsMalformed(t *testing.T) {
	resets := tokenNow.Add(2 * time.Hour)
	for name, primary := range map[string]obj{
		"a share above 100":   {"used_percent": 250.0, "window_minutes": 300, "resets_at": resets.Unix()},
		"a negative share":    {"used_percent": -1.0, "window_minutes": 300, "resets_at": resets.Unix()},
		"no window":           {"used_percent": 10.0, "window_minutes": nil, "resets_at": resets.Unix()},
		"a fractional window": {"used_percent": 10.0, "window_minutes": 299.5, "resets_at": resets.Unix()},
		"a text reset":        {"used_percent": 10.0, "window_minutes": 300, "resets_at": "soon"},
	} {
		t.Run(name, func(t *testing.T) {
			line := codexTotalLine(todayStamp, 500, 200, 50)
			line["payload"].(obj)["rate_limits"] = obj{"primary": primary}
			scanner, _ := codexTokenScanner(t, tokenNow.Add(-48*time.Hour), line)

			view := filledView(t, scanner, ScanOptions{})
			if view.PlanLimit != nil {
				t.Errorf("plan limit = %s, want none", asJSON(t, view.PlanLimit))
			}
			wantTokens(t, "tokens of the same line", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 300, CacheRead: 200, Output: 50})
		})
	}
}
