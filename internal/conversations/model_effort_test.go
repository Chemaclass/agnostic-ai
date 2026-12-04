package conversations

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func jsonLine(t *testing.T, event obj) string {
	t.Helper()
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw) + "\n"
}

func agentTurn(t *testing.T, model, effort string) string {
	t.Helper()
	event := obj{"type": "assistant", "timestamp": "2026-11-14T09:00:00Z", "message": obj{"role": "assistant", "model": model, "content": []obj{{"type": "text", "text": "Done."}}}}
	if effort != "" {
		event["effort"] = effort
		event["perTurnEffort"] = effort
	}
	return jsonLine(t, event)
}

func TestClaudeMeta_KeepsTheModelAndEffortOfTheLatestTurn(t *testing.T) {
	scanner, stores := testScanner(t, nil, fakeProcesses{})
	scanner.claude = map[string]claudeCacheEntry{}
	file := filepath.Join(stores.ClaudeDir, "projects", "demo", idSafari+".jsonl")
	prompt := jsonLine(t, typedPrompt("Fix the parser"))
	synthetic := jsonLine(t, obj{"type": "assistant", "isApiErrorMessage": true, "message": obj{"role": "assistant", "model": "<synthetic>", "content": []obj{{"type": "text", "text": "API Error"}}}})
	write(t, file, prompt+agentTurn(t, "claude-opus-5-5", "high")+synthetic)

	meta, _ := scanner.claudeMeta(file)
	if meta.ran != (runsOn{model: "claude-opus-5-5", effort: "high"}) {
		t.Errorf("a synthetic error line must not replace the model, actual %+v", meta.ran)
	}

	// /model and /effort take effect on the next turn the agent writes.
	write(t, file, prompt+agentTurn(t, "claude-opus-5-5", "high")+prompt+agentTurn(t, "claude-haiku-5-5", "low"))
	if meta, _ := scanner.claudeMeta(file); meta.ran != (runsOn{model: "claude-haiku-5-5", effort: "low"}) {
		t.Errorf("after a switch the row must show the latest turn, actual %+v", meta.ran)
	}

	bare := filepath.Join(stores.ClaudeDir, "projects", "demo", "bare.jsonl")
	write(t, bare, prompt+agentTurn(t, "", ""))
	if meta, _ := scanner.claudeMeta(bare); meta.ran != (runsOn{}) {
		t.Errorf("a transcript without the fields must leave both empty, actual %+v", meta.ran)
	}
}

func TestClaudeMeta_ReadsTheModelBehindALargeToolResult(t *testing.T) {
	scanner, stores := testScanner(t, nil, fakeProcesses{})
	scanner.claude = map[string]claudeCacheEntry{}
	file := filepath.Join(stores.ClaudeDir, "projects", "demo", idSafari+".jsonl")
	// The last claudeWindow bytes hold only part of a tool result, so the
	// reply and the model come from the wider look back.
	write(t, file, jsonLine(t, typedPrompt("Read the logs"))+jsonLine(t, toolResultLine(strings.Repeat("x", 100<<10)))+agentTurn(t, "claude-sonnet-5-5", "medium")+jsonLine(t, toolResultLine(strings.Repeat("x", 100<<10))))

	if meta, _ := scanner.claudeMeta(file); meta.ran != (runsOn{model: "claude-sonnet-5-5", effort: "medium"}) {
		t.Errorf("model and effort behind a large tool result, actual %+v", meta.ran)
	}
}

func TestCodexTurnOf_KeepsTheNewestTurnContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	turnContext := func(model, effort string) string {
		return fmt.Sprintf(`{"type":"turn_context","payload":{"cwd":"/tmp","model":%q,"effort":%q}}`, model, effort) + "\n"
	}
	started, completed := `{"type":"event_msg","payload":{"type":"task_started"}}`+"\n", `{"type":"event_msg","payload":{"type":"task_complete"}}`+"\n"
	write(t, path, started+turnContext("gpt-6.2-sol", "xhigh")+completed+started+turnContext("gpt-6.2-terra", "ultra")+completed)

	if turn := codexTurnOf(path); turn.ran != (runsOn{model: "gpt-6.2-terra", effort: "ultra"}) || turn.running {
		t.Errorf("a switch mid-session must show the latest turn context, actual %+v", turn)
	}

	write(t, path, started+completed)
	if turn := codexTurnOf(path); turn.ran != (runsOn{}) {
		t.Errorf("a rollout without a turn context must leave both empty, actual %+v", turn.ran)
	}
}

func TestScan_ShowsTheModelAndEffortOfCodexThreads(t *testing.T) {
	const live, closed, bare = "55555555-5555-4555-8555-555555555555", "66666666-6666-4666-8666-666666666666", "77777777-7777-4777-8777-777777777777"
	codexDir := filepath.Join(t.TempDir(), ".codex")
	rollout := func(id string) string {
		return filepath.Join(codexDir, "sessions", "2026", "11", "07", "rollout-"+id+".jsonl")
	}
	thread := func(id string) string {
		return fmt.Sprintf(`{"id":%q,"cwd":"/tmp/app","created_at_ms":1762500000000,"updated_at_ms":1762510000000,"originator":"codex-tui","source":"cli","name":"Thread","rollout_path":%q}`, id, rollout(id))
	}
	scanner, stores := testScanner(t, fakeStores(t, map[string]string{
		"state_5.sqlite|FROM threads": "[" + strings.Join([]string{thread(live), thread(closed), thread(bare)}, ",") + "]",
	}), fakeProcesses{held: map[string]int{live + ".lock": 1}})
	stores.CodexDir = codexDir
	scanner.Stores = stores
	write(t, filepath.Join(codexDir, "state_5.sqlite"), "")
	write(t, filepath.Join(codexDir, "thread-writer-locks", live+".lock"), "")
	turn := func(model, effort string) string {
		return fmt.Sprintf(`{"type":"turn_context","payload":{"model":%q,"effort":%q}}`, model, effort) + "\n" + `{"type":"event_msg","payload":{"type":"task_complete"}}` + "\n"
	}
	write(t, rollout(live), turn("gpt-6.2-sol", "high"))
	write(t, rollout(closed), turn("gpt-6.2-sol", "low")+turn("gpt-6.2-terra", "ultra"))
	write(t, rollout(bare), `{"type":"event_msg","payload":{"type":"task_complete"}}`+"\n")

	view := scanner.Scan(context.Background(), ScanOptions{})

	for id, want := range map[string]runsOn{live: {model: "gpt-6.2-sol", effort: "high"}, closed: {model: "gpt-6.2-terra", effort: "ultra"}, bare: {}} {
		if c := byID(t, view, id); c.Model != want.model || c.Effort != want.effort {
			t.Errorf("thread %s runs on %q %q, want %+v", id, c.Model, c.Effort, want)
		}
	}
	if err := os.Remove(rollout(closed)); err != nil {
		t.Fatal(err)
	}
	if c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), closed); c.Model != "" {
		t.Errorf("a rollout that is gone must not keep its old model, actual %q", c.Model)
	}
}

func TestRunsOn_LeavesInlineSubagentLinesOutOfTheSession(t *testing.T) {
	var parent runsOn
	inline := jsonLine(t, obj{"type": "assistant", "isSidechain": true, "effort": "low", "message": obj{"model": "claude-haiku-5-5"}})
	eachClaudeLine([]byte(agentTurn(t, "claude-opus-5-5", "high")+inline), parent.visit)
	if parent != (runsOn{model: "claude-opus-5-5", effort: "high"}) {
		t.Errorf("an inline subagent's line must not change the session's row, actual %+v", parent)
	}
}

func TestClaudeMeta_TakesModelAndEffortFromOneTurn(t *testing.T) {
	scanner, stores := testScanner(t, nil, fakeProcesses{})
	scanner.claude = map[string]claudeCacheEntry{}
	file := filepath.Join(stores.ClaudeDir, "projects", "demo", idSafari+".jsonl")
	write(t, file, jsonLine(t, typedPrompt("Fix it"))+agentTurn(t, "claude-opus-5-5", "high")+agentTurn(t, "claude-haiku-5-5", ""))

	if meta, _ := scanner.claudeMeta(file); meta.ran != (runsOn{model: "claude-haiku-5-5"}) {
		t.Errorf("a turn with no effort must not keep the previous turn's, actual %+v", meta.ran)
	}
}

func TestCodexRan_KeepsTheLastValueWhenALongTurnPushesItsContextOutOfTheTail(t *testing.T) {
	scanner, _ := testScanner(t, nil, fakeProcesses{})
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	head := `{"type":"turn_context","payload":{"model":"gpt-6.2-sol","effort":"ultra"}}` + "\n"
	write(t, path, head)
	page := []Conversation{{Tool: ToolCodex, ID: "a", rollout: path}}
	scanner.codexRanOnPage(page)
	if page[0].Model != "gpt-6.2-sol" {
		t.Fatalf("first read, actual %q", page[0].Model)
	}
	filler := `{"type":"response_item","payload":{"type":"message","text":"` + strings.Repeat("x", 1000) + `"}}` + "\n"
	write(t, path, head+strings.Repeat(filler, codexRolloutTail/len(filler)+10))
	page[0].Model, page[0].Effort = "", ""
	scanner.codexRanOnPage(page)
	if page[0].Model != "gpt-6.2-sol" || page[0].Effort != "ultra" {
		t.Errorf("a tail with no turn context must keep the value read before, actual %q %q", page[0].Model, page[0].Effort)
	}
}

func TestScan_FallsBackToTheCodexIndexWhenTheRolloutTailHoldsNoTurnContext(t *testing.T) {
	const id = "88888888-8888-4888-8888-888888888888"
	codexDir := filepath.Join(t.TempDir(), ".codex")
	rollout := filepath.Join(codexDir, "sessions", "2026", "11", "07", "rollout-"+id+".jsonl")
	scanner, stores := testScanner(t, fakeStores(t, map[string]string{
		"state_5.sqlite|FROM threads": fmt.Sprintf(`[{"id":%q,"cwd":"/tmp/app","created_at_ms":1762500000000,"updated_at_ms":1762510000000,"originator":"codex-tui","source":"cli","name":"Long","rollout_path":%q,"model":"gpt-6.2-sol","reasoning_effort":"xhigh"}]`, id, rollout),
	}), fakeProcesses{})
	stores.CodexDir = codexDir
	scanner.Stores = stores
	write(t, filepath.Join(codexDir, "state_5.sqlite"), "")
	filler := `{"type":"response_item","payload":{"type":"message","text":"` + strings.Repeat("x", 1000) + `"}}` + "\n"
	write(t, rollout, `{"type":"turn_context","payload":{"model":"gpt-6.2-terra","effort":"ultra"}}`+"\n"+strings.Repeat(filler, codexRolloutTail/len(filler)+10))

	if c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), id); c.Model != "gpt-6.2-sol" || c.Effort != "xhigh" {
		t.Errorf("a fresh scanner whose tail read finds no turn context must use the index, actual %q %q", c.Model, c.Effort)
	}
}

func TestScan_ShowsTheModelAndEffortOfAClaudeCodeSession(t *testing.T) {
	scanner, stores := testScanner(t, nil, fakeProcesses{})
	file := filepath.Join(stores.ClaudeDir, "projects", "demo", idSafari+".jsonl")
	perTurn := jsonLine(t, obj{"type": "assistant", "timestamp": "2026-11-14T09:00:00Z", "perTurnEffort": "max", "message": obj{"role": "assistant", "model": "claude-opus-5-5", "content": []obj{{"type": "text", "text": "Done."}}}})
	write(t, file, jsonLine(t, typedPrompt("Fix the parser"))+perTurn)

	if c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari); c.Model != "claude-opus-5-5" || c.Effort != "max" {
		t.Errorf("the row must carry the model and the effort set for one turn, actual %q %q", c.Model, c.Effort)
	}
}

func TestClaudeMeta_KeepsTheModelWhenACompactionPushesItBeyondTheLookBack(t *testing.T) {
	scanner, stores := testScanner(t, nil, fakeProcesses{})
	scanner.claude = map[string]claudeCacheEntry{}
	file := filepath.Join(stores.ClaudeDir, "projects", "demo", idSafari+".jsonl")
	start := jsonLine(t, typedPrompt("Fix the parser")) + agentTurn(t, "claude-opus-5-5", "high")
	write(t, file, start)
	scanner.claudeMeta(file)

	write(t, file, start+jsonLine(t, toolResultLine(strings.Repeat("x", claudeReplyWindow+claudeWindow))))

	if meta, _ := scanner.claudeMeta(file); meta.ran != (runsOn{model: "claude-opus-5-5", effort: "high"}) {
		t.Errorf("a read that finds no agent line must keep the value read before, actual %+v", meta.ran)
	}
}

func TestCodexRan_ReadsARolloutAgainOnlyWhenItChanges(t *testing.T) {
	scanner, _ := testScanner(t, nil, fakeProcesses{})
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	turn := func(model string) string {
		return fmt.Sprintf(`{"type":"turn_context","payload":{"model":%q,"effort":"high"}}`, model) + "\n"
	}
	write(t, path, turn("gpt-6.2-sol"))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	page := []Conversation{{Tool: ToolCodex, ID: "a", rollout: path}}
	scanner.codexRanOnPage(page)

	// Same size and time: the scanner must not notice the new content.
	write(t, path, turn("gpt-6.2-air"))
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	scanner.codexRanOnPage(page)
	if page[0].Model != "gpt-6.2-sol" {
		t.Errorf("an unchanged rollout must not be read again, actual %q", page[0].Model)
	}

	write(t, path, turn("gpt-6.2-sol")+turn("gpt-6.2-terra"))
	scanner.codexRanOnPage(page)
	if page[0].Model != "gpt-6.2-terra" {
		t.Errorf("a changed rollout must be read again, actual %q", page[0].Model)
	}
}

func TestCodexRan_TakesTheIndexValueOnceItChanges(t *testing.T) {
	scanner, _ := testScanner(t, nil, fakeProcesses{})
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	before, after := runsOn{model: "gpt-6.2-sol", effort: "high"}, runsOn{model: "gpt-6.2-terra", effort: "low"}

	scanner.keepCodexRan(path, "1", runsOn{model: "gpt-6.2-sol", effort: "ultra"}, before)
	if ran := scanner.keepCodexRan(path, "2", runsOn{}, before); ran.effort != "ultra" {
		t.Errorf("an unchanged index must keep the value read from the rollout, actual %+v", ran)
	}
	if ran := scanner.keepCodexRan(path, "3", runsOn{}, after); ran != after {
		t.Errorf("a changed index is newer than the value read before, actual %+v", ran)
	}
}

func TestScan_ShowsTheIndexValueOfALiveCodexThreadWithNoTurnContext(t *testing.T) {
	const live, gone = "99999999-9999-4999-8999-999999999999", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	codexDir := filepath.Join(t.TempDir(), ".codex")
	rollout := func(id string) string {
		return filepath.Join(codexDir, "sessions", "2026", "11", "07", "rollout-"+id+".jsonl")
	}
	thread := func(id string) string {
		return fmt.Sprintf(`{"id":%q,"cwd":"/tmp/app","created_at_ms":1762500000000,"updated_at_ms":1762510000000,"originator":"codex-tui","source":"cli","name":"Thread","rollout_path":%q,"model":"gpt-6.2-sol","reasoning_effort":"xhigh"}`, id, rollout(id))
	}
	threads := []string{thread(live), thread(gone)}
	scanner, stores := testScanner(t, func(_ context.Context, db, query string) ([]json.RawMessage, error) {
		var rows []json.RawMessage
		if filepath.Base(db) == "state_5.sqlite" && strings.Contains(query, "FROM threads") {
			for _, row := range threads {
				rows = append(rows, json.RawMessage(row))
			}
		}
		return rows, nil
	}, fakeProcesses{held: map[string]int{live + ".lock": 1}})
	stores.CodexDir = codexDir
	scanner.Stores = stores
	write(t, filepath.Join(codexDir, "state_5.sqlite"), "")
	write(t, filepath.Join(codexDir, "thread-writer-locks", live+".lock"), "")
	write(t, rollout(live), `{"type":"event_msg","payload":{"type":"task_started"}}`+"\n")
	write(t, rollout(gone), `{"type":"turn_context","payload":{"model":"gpt-6.2-terra","effort":"low"}}`+"\n")

	if c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), live); c.Model != "gpt-6.2-sol" || c.Effort != "xhigh" {
		t.Errorf("a live thread whose tail holds no turn context must use the index, actual %q %q", c.Model, c.Effort)
	}
	if _, ok := scanner.codexRan[rollout(gone)]; !ok {
		t.Fatal("the closed thread on the page must be cached")
	}

	threads = threads[:1]
	scanner.Scan(context.Background(), ScanOptions{})
	if _, ok := scanner.codexRan[rollout(gone)]; ok {
		t.Error("a thread that left the index must leave the cache")
	}
}
