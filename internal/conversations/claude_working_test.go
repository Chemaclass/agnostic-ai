package conversations

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestScan_ClaudeWorkingSinceUsesTheLatestPromptOfTheCurrentTurn(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{alive: map[int]bool{77: true}})
	first := typedPrompt("Review the parser")
	latest := typedPrompt("Check the empty input")
	latest["timestamp"] = "2026-11-07T08:03:00.333Z"
	result := toolResultLine("ok")
	result["timestamp"] = "2026-11-07T08:04:00Z"
	notice := typedPrompt("A teammate finished")
	notice["timestamp"] = "2026-11-07T08:05:00Z"
	notice["origin"] = obj{"kind": "peer"}
	queue := obj{"type": "queue-operation", "operation": "enqueue", "timestamp": "2026-11-07T08:06:00Z", "content": "Do this next"}
	summary := typedPrompt("Compacted transcript")
	summary["timestamp"] = "2026-11-07T08:07:00Z"
	summary["isCompactSummary"] = true
	writeSession(t, stores, idCache, first, latest, result, notice, queue, summary)

	for _, step := range []struct {
		status, want string
	}{
		{"busy", "2026-11-07T08:03:00Z"},
		{"waiting", ""},
		{"busy", "2026-11-07T08:03:00Z"},
		{"idle", ""},
	} {
		writeClaudeProcess(t, stores, 77, idCache, step.status)
		got := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idCache)
		if got.WorkingSince != step.want {
			t.Errorf("%s working since = %q, want %q", step.status, got.WorkingSince, step.want)
		}
		if step.want == "" && strings.Contains(asJSON(t, got), `"workingSince"`) {
			t.Errorf("%s row includes workingSince", step.status)
		}
	}

	write(t, filepath.Join(stores.ClaudeDir, "sessions", "77.json"), lines(obj{
		"pid": 77, "sessionId": idCache, "status": "busy", "startedAt": parseStamp("2026-11-07T09:00:00Z").UnixMilli(),
	}))
	if got := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idCache); got.WorkingSince != "" {
		t.Errorf("prompt before the process began = %q", got.WorkingSince)
	}
}

func TestScan_ClaudeWorkingSinceOmitsAnUnknownTurnStart(t *testing.T) {
	ended := obj{"type": "assistant", "timestamp": "2026-11-07T08:03:00Z", "message": obj{"stop_reason": "end_turn", "content": []obj{textPart("Done")}}}
	future := typedPrompt("Check the test")
	future["timestamp"] = "2026-11-07T13:00:00Z"
	invalid := typedPrompt("Check the test again")
	invalid["timestamp"] = "unknown"
	clear := typedPrompt("<command-name>/clear</command-name><command-message>clear</command-message><command-args></command-args>")
	local := obj{"type": "system", "subtype": "local_command", "content": "<local-command-stdout>Output</local-command-stdout>"}
	large := agentLine(textPart(strings.Repeat("x", 2*claudeWindow)))
	for _, tc := range []struct {
		name string
		tail []any
	}{
		{"previous turn ended", []any{ended, agentLine(textPart("Working without a recorded prompt"))}},
		{"previous turn duration", []any{obj{"type": "system", "subtype": "turn_duration"}}},
		{"future prompt", []any{future}},
		{"invalid timestamp", []any{invalid}},
		{"reset by clear", []any{clear}},
		{"completed local command", []any{typedPrompt("<command-name>/context</command-name>"), local}},
		{"outside the transcript tail", []any{large, agentLine(textPart("Still working"))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scanner, stores := testScanner(t, noSQLite, fakeProcesses{alive: map[int]bool{77: true}})
			writeSession(t, stores, idCache, append([]any{typedPrompt("Check the parser")}, tc.tail...)...)
			writeClaudeProcess(t, stores, 77, idCache, "busy")
			got := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idCache)
			if got.Activity != ActivityWorking || got.WorkingSince != "" {
				t.Errorf("activity = %q, working since = %q", got.Activity, got.WorkingSince)
			}
		})
	}
}

func TestHoldForPermission_ClearsWorkingSince(t *testing.T) {
	row := Conversation{Activity: ActivityWorking, State: StateWorking, WorkingSince: "2026-11-07T08:03:00Z"}
	row.HoldForPermission("Bash", "make test", parseStamp("2026-11-07T08:05:00Z"))
	if row.Activity != ActivityWaiting || row.WorkingSince != "" {
		t.Errorf("activity = %q, working since = %q", row.Activity, row.WorkingSince)
	}
}
