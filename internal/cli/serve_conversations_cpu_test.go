package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

type workingCPUProcesses struct {
	runningProcesses
	read func() conversations.ProcessUsageSample
}

func (p workingCPUProcesses) Usage(conversations.ProcessUsageSample) (conversations.ProcessUsageSample, error) {
	return p.read(), nil
}

func TestConversationsHandler_RefreshesCPUWithUnchangedStores(t *testing.T) {
	handler, _, _ := conversationsFixture(t, true)
	start := time.Date(2026, 11, 7, 8, 0, 5, 0, time.UTC)
	var seconds atomic.Int64
	handler.scanner.Now = func() time.Time { return start.Add(time.Duration(seconds.Load()) * time.Second) }
	var reads int
	handler.scanner.Processes = workingCPUProcesses{
		runningProcesses: runningProcesses{pid: 4242},
		read: func() conversations.ProcessUsageSample {
			reads++
			return conversations.ProcessUsageSample{Instant: true, Processes: map[int]conversations.ProcessUsageReading{
				4242: {BornAt: start.Add(-time.Hour), Percent: float64(20 * reads)},
				4243: {Parent: 4242, Percent: 30},
			}}
		},
	}
	path := filepath.Join(handler.scanner.Stores.ClaudeDir, "sessions", "4242.json")
	writeTestFile(t, path, `{"pid":4242,"sessionId":"`+inProject+`","status":"busy"}`)

	get, decode := cpuListRequests(t, handler)
	if view := decode(get("")); view.CPUTotalPercent != 50 || view.CPURefreshSeconds != 5 || view.CPUCores == 0 {
		t.Fatalf("first CPU sample = %d%%, cores = %d, sampling = %v", view.CPUTotalPercent, view.CPUCores, view.CPURefreshSeconds)
	}
	warm := get("")
	if rec := get(warm.Header().Get("ETag")); rec.Code != http.StatusNotModified || reads != 1 {
		t.Errorf("same sample gave status %d after %d reads", rec.Code, reads)
	}
	seconds.Store(5)
	now := get(warm.Header().Get("ETag"))
	if view := decode(now); view.CPUTotalPercent != 70 || reads != 2 {
		t.Errorf("next CPU sample = %d%% after %d reads, want 70%% after two", view.CPUTotalPercent, reads)
	} else {
		for _, row := range view.Conversations {
			if row.ID == inProject && (row.CPUPercent != 70 || row.CPUAgentPercent != 40) {
				t.Errorf("working row CPU = %d%% with the agent at %d%%, want 70%% and 40%%", row.CPUPercent, row.CPUAgentPercent)
			}
			if row.ID != inProject && (row.CPUPercent != 0 || row.CPUAgentPercent != 0) {
				t.Errorf("unknown row %s showed CPU", row.ID)
			}
		}
	}
	writeTestFile(t, path, `{"pid":4242,"sessionId":"`+inProject+`","status":"idle"}`)
	seconds.Store(10)
	if view := decode(get(now.Header().Get("ETag"))); view.CPURefreshSeconds != 0 || view.CPUTotalPercent != 0 || reads != 2 {
		t.Errorf("idle update = %d%%, sampling = %v, reads = %d", view.CPUTotalPercent, view.CPURefreshSeconds, reads)
	}
}

func TestConversationsHandler_SearchKeepsItsTagAcrossCPUSamples(t *testing.T) {
	handler, _, _ := conversationsFixture(t, true)
	start := time.Date(2026, 11, 7, 8, 0, 5, 0, time.UTC)
	var seconds atomic.Int64
	handler.scanner.Now = func() time.Time { return start.Add(time.Duration(seconds.Load()) * time.Second) }
	var reads int
	handler.scanner.Processes = workingCPUProcesses{
		runningProcesses: runningProcesses{pid: 4242},
		read: func() conversations.ProcessUsageSample {
			reads++
			return conversations.ProcessUsageSample{Instant: true, Processes: map[int]conversations.ProcessUsageReading{
				4242: {BornAt: start.Add(-time.Hour), Percent: 20},
			}}
		},
	}
	writeTestFile(t, filepath.Join(handler.scanner.Stores.ClaudeDir, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+inProject+`","status":"busy"}`)

	get, decode := cpuListRequests(t, handler)
	if view := decode(get("")); view.CPURefreshSeconds != 5 {
		t.Fatalf("list sampling = %v, want 5", view.CPURefreshSeconds)
	}
	search := func(tag string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/views/conversations?q=project", nil)
		request.Header.Set("If-None-Match", tag)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	first := search("")
	view := decode(first)
	if view.CPURefreshSeconds != 0 || view.CPUTotalPercent != 0 || view.CPUCores != 0 {
		t.Errorf("search sampling = %v, total = %d%%, cores = %d, want no CPU figures", view.CPURefreshSeconds, view.CPUTotalPercent, view.CPUCores)
	}
	for _, row := range view.Conversations {
		if row.CPUPercent != 0 || row.CPUAgentPercent != 0 {
			t.Errorf("search row %s showed %d%% CPU", row.ID, row.CPUPercent)
		}
	}
	seconds.Store(5)
	if rec := search(first.Header().Get("ETag")); rec.Code != http.StatusNotModified {
		t.Errorf("search after a CPU interval gave status %d, want 304", rec.Code)
	}
}

func cpuListRequests(t *testing.T, handler http.Handler) (func(string) *httptest.ResponseRecorder, func(*httptest.ResponseRecorder) conversations.View) {
	t.Helper()
	get := func(tag string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/views/conversations", nil)
		request.Header.Set("If-None-Match", tag)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	decode := func(rec *httptest.ResponseRecorder) (view conversations.View) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("conversation list status %d: %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	return get, decode
}
