package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessUsage_ReapedChildKeepsOnlyTheNewCPUTime(t *testing.T) {
	first := time.Unix(1, 0)
	before := ProcessUsageSample{TakenAt: first, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, Own: time.Second},
		11: {Parent: 10, Started: 11, Own: 800 * time.Millisecond},
	}}
	current := ProcessUsageSample{TakenAt: first.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, Own: time.Second, Reaped: time.Second},
	}}
	usage := newCPUUsage(before, current)
	if got, known := usage.percent([]int{10}); !known || math.Abs(got-20) > 0.00001 {
		t.Errorf("CPU = %v, known = %v, want 20%%", got, known)
	}
}

func TestProcessUsage_CountsOverlappingTreesOnce(t *testing.T) {
	sample := ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{
		10: {Percent: 50},
		11: {Parent: 10, Percent: 80},
		12: {Parent: 11, Percent: 50},
		20: {Percent: 90},
		30: {Percent: 900},
	}}
	usage := newCPUUsage(ProcessUsageSample{}, sample)
	if got, known := usage.percent([]int{10, 11, 20}); !known || got != 270 {
		t.Errorf("CPU = %v, known = %v, want 270%%", got, known)
	}
}

func TestProcessUsage_OmitsReusedRootAndCountsLiveChildDeltas(t *testing.T) {
	first := time.Unix(10, 0)
	before := ProcessUsageSample{TakenAt: first, Processes: map[int]ProcessUsageReading{
		10: {Started: 10},
		11: {Parent: 10, Started: 11, Own: 200 * time.Millisecond},
		12: {Parent: 10, Started: 12, Own: time.Second},
		20: {Started: 20},
	}}
	current := ProcessUsageSample{TakenAt: first.Add(time.Second), Processes: map[int]ProcessUsageReading{
		10: {Started: 10, Own: 200 * time.Millisecond},
		11: {Parent: 10, Started: 11, Own: 400 * time.Millisecond},
		20: {Started: 25, Own: 800 * time.Millisecond},
	}}
	usage := newCPUUsage(before, current)
	if got, known := usage.percent([]int{10, 20}); !known || math.Abs(got-40) > 0.00001 {
		t.Errorf("CPU = %v, known = %v, want 40%% from the same root only", got, known)
	}
	if got, known := usage.percent([]int{20}); known {
		t.Errorf("reused root CPU = %v, want unknown", got)
	}
	if got, known := newCPUUsage(ProcessUsageSample{}, current).percent([]int{10}); known {
		t.Errorf("first sample CPU = %v, want unknown", got)
	}
}

func TestProcessUsage_CountsNewChildDuringCounterInterval(t *testing.T) {
	first := time.Unix(1, 0)
	before := ProcessUsageSample{TakenAt: first, Processes: map[int]ProcessUsageReading{
		10: {Started: 10},
	}}
	current := ProcessUsageSample{TakenAt: first.Add(5 * time.Second), Processes: map[int]ProcessUsageReading{
		10: {Started: 10},
		11: {Parent: 10, Started: 11, BornAt: first.Add(time.Second), Own: 4 * time.Second},
	}}
	if got, known := newCPUUsage(before, current).percent([]int{10}); !known || got != 80 {
		t.Errorf("CPU = %v, known = %v, want the new child's 80%%", got, known)
	}
}

func TestWorkingPID_UsesDesktopLockWithoutChangingItsRoute(t *testing.T) {
	scanner, stores := testScanner(t, nil, fakeProcesses{held: map[string]int{"desktop.lock": 42}})
	dir := filepath.Join(stores.CodexDir, "thread-writer-locks")
	write(t, filepath.Join(dir, "desktop.lock"), "")
	rows := []Conversation{{ID: "desktop", App: AppDesktop, Activity: ActivityWorking, State: StateWorking, Open: Route{Kind: RouteLink}}}
	if _, err := scanner.markLiveCodexThreads(rows, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := rows[0].workingPID(); got != 42 || rows[0].Open.Kind != RouteLink {
		t.Errorf("desktop PID = %d, route = %s, want 42 and link", got, rows[0].Open.Kind)
	}
}

func TestScopedCodexCPU_LeavesOutAWriterSharedWithAnotherProject(t *testing.T) {
	one := filepath.Join(t.TempDir(), "one")
	two := filepath.Join(t.TempDir(), "two")
	rows := []Conversation{
		{ID: "first", Folder: one, Live: true, Activity: ActivityWorking, State: StateWorking, cpuPID: 42},
		{ID: "second", Folder: two, Live: true, Activity: ActivityWorking, State: StateWorking, cpuPID: 42},
		{ID: "independent", Folder: one, Live: true, Activity: ActivityWorking, State: StateWorking, cpuPID: 16},
		{ID: "shared-helper", Folder: one, Live: true, Activity: ActivityWorking, State: StateWorking, cpuPID: 20,
			Helpers: []helper{{cpuRoot: cpuRoot{pid: 42}}}},
	}
	scoped := withinCodex(rows, []string{one})
	if len(scoped) != 3 || scoped[0].workingPID() != 0 || scoped[1].workingPID() != 16 || scoped[2].workingPID() != 0 {
		t.Errorf("scoped rows = %+v, want only the independent CPU reading", scoped)
	}
}

func TestWorkingPID_UsesKnownWorkingLocalSessions(t *testing.T) {
	active := Conversation{Live: true, Activity: ActivityWorking, State: StateWorking, App: AppCLI, process: &liveProcess{PID: 10}}
	for _, test := range []struct {
		name   string
		change func(*Conversation)
		want   int
	}{
		{"working", func(*Conversation) {}, 10},
		{"waiting", func(c *Conversation) { c.Activity = ActivityWaiting }, 0},
		{"idle", func(c *Conversation) { c.Activity = ActivityIdle }, 0},
		{"idle parent with a working helper", func(c *Conversation) { c.Activity = ActivityIdle; count := 1; c.WorkingSubagents = &count }, 10},
		{"Codex parent with a working helper", func(c *Conversation) { c.Activity = ""; count := 1; c.WorkingSubagents = &count }, 10},
		{"archived", func(c *Conversation) { c.State = StateCompleted }, 0},
		{"cloud", func(c *Conversation) { c.App = AppCloud }, 0},
		{"unknown PID", func(c *Conversation) { c.process = nil }, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := active
			test.change(&changed)
			if got := changed.workingPID(); got != test.want {
				t.Errorf("working PID = %d, want %d", got, test.want)
			}
		})
	}
}

func TestView_FillsScopeCPURegardlessOfPageAndSkipsUnknownRows(t *testing.T) {
	visible := Ref{Tool: ToolClaude, ID: "shown"}
	hidden := Ref{Tool: ToolCodex, ID: "outside-page"}
	waiting := Ref{Tool: ToolCodex, ID: "waiting"}
	born, observed := time.Unix(1, 0), time.Unix(2, 0)
	view := View{
		Conversations: []Conversation{
			{Tool: visible.Tool, ID: visible.ID, Activity: ActivityWorking},
			{Tool: waiting.Tool, ID: waiting.ID, Activity: ActivityWaiting},
			{Tool: ToolClaude, ID: "unknown", Activity: ActivityWorking},
		},
		cpuRoots: map[Ref]cpuRoot{
			visible: {pid: 10, observedAt: observed, helpers: []cpuRoot{
				{pid: 11, observedAt: observed},
				{pid: 40, observedAt: observed},
			}},
			hidden: {pid: 20, observedAt: observed}, waiting: {pid: 30, observedAt: observed},
		},
	}
	sample := ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{
		10: {BornAt: born, Percent: 70}, 11: {Parent: 10, BornAt: born, Percent: 50},
		20: {BornAt: born, Percent: 200}, 30: {BornAt: born, Percent: 300}, 40: {BornAt: born, Percent: 90},
	}}
	view.ExcludeCPU(waiting)
	view.fillCPU(newCPUUsage(ProcessUsageSample{}, sample), 8, func(Ref, cpuRoot) bool { return true })
	if view.CPUCores != 8 || view.CPUTotalPercent != 410 {
		t.Errorf("view CPU = %d%%, cores = %d, want 410%% on eight cores", view.CPUTotalPercent, view.CPUCores)
	}
	if got := view.Conversations[0].CPUPercent; got != 210 {
		t.Errorf("working row CPU = %d%%, want 210%%", got)
	}
	for _, row := range view.Conversations[1:] {
		if row.CPUPercent != 0 {
			t.Errorf("%s unexpectedly showed %d%% CPU", row.ID, row.CPUPercent)
		}
	}
}

func TestView_SplitsTheAgentFromTheCommandsItStarted(t *testing.T) {
	busy := Ref{Tool: ToolClaude, ID: "busy"}
	quiet := Ref{Tool: ToolClaude, ID: "quiet"}
	capped := Ref{Tool: ToolCodex, ID: "capped"}
	born, observed := time.Unix(1, 0), time.Unix(2, 0)
	view := View{
		Conversations: []Conversation{
			{Tool: busy.Tool, ID: busy.ID, Activity: ActivityWorking},
			{Tool: quiet.Tool, ID: quiet.ID, Activity: ActivityWorking},
			{Tool: capped.Tool, ID: capped.ID, Activity: ActivityWorking},
		},
		cpuRoots: map[Ref]cpuRoot{
			busy:   {pid: 10, observedAt: observed},
			quiet:  {pid: 20, observedAt: observed},
			capped: {pid: 30, observedAt: observed},
		},
	}
	sample := ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{
		10: {BornAt: born, Percent: 6}, 11: {Parent: 10, BornAt: born, Percent: 200}, 12: {Parent: 11, BornAt: born, Percent: 74},
		20: {BornAt: born, Percent: 0.4}, 21: {Parent: 20, BornAt: born, Percent: 30},
		30: {BornAt: born, Percent: 450},
	}}
	view.fillCPU(newCPUUsage(ProcessUsageSample{}, sample), 4, func(Ref, cpuRoot) bool { return true })
	for i, want := range []struct{ all, agent int }{{280, 6}, {30, 0}, {400, 400}} {
		row := view.Conversations[i]
		if row.CPUPercent != want.all || row.CPUAgentPercent != want.agent {
			t.Errorf("%s CPU = %d%% with the agent at %d%%, want %d%% and %d%%", row.ID, row.CPUPercent, row.CPUAgentPercent, want.all, want.agent)
		}
		if row.CPUAgentPercent > row.CPUPercent || view.CPUTotalPercent < row.CPUPercent {
			t.Errorf("%s agent %d%%, row %d%%, total %d%% are out of order", row.ID, row.CPUAgentPercent, row.CPUPercent, view.CPUTotalPercent)
		}
	}
	raw, err := json.Marshal(view.Conversations[1])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "cpuAgentPercent") {
		t.Errorf("row with an idle agent process still carries the agent figure: %s", raw)
	}
}

func TestView_LeavesOutTheAgentFigureWithoutARowFigure(t *testing.T) {
	ref := Ref{Tool: ToolClaude, ID: "session"}
	born, observed := time.Unix(1, 0), time.Unix(2, 0)
	sample := ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{10: {BornAt: born, Percent: 40}}}
	for _, test := range []struct {
		name string
		row  Conversation
		root cpuRoot
	}{
		{"not working", Conversation{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWaiting}, cpuRoot{pid: 10, observedAt: observed}},
		{"unknown process", Conversation{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking}, cpuRoot{pid: 99, observedAt: observed}},
	} {
		t.Run(test.name, func(t *testing.T) {
			view := View{Conversations: []Conversation{test.row}, cpuRoots: map[Ref]cpuRoot{ref: test.root}}
			view.fillCPU(newCPUUsage(ProcessUsageSample{}, sample), 4, func(Ref, cpuRoot) bool { return true })
			if row := view.Conversations[0]; row.CPUPercent != 0 || row.CPUAgentPercent != 0 {
				t.Errorf("CPU = %d%% with the agent at %d%%, want neither", row.CPUPercent, row.CPUAgentPercent)
			}
		})
	}
}

func TestView_AgentFigureLeavesOutFinishedChildrenOnTheCounterPath(t *testing.T) {
	ref := Ref{Tool: ToolClaude, ID: "session"}
	first := time.Unix(10, 0)
	root := cpuRoot{pid: 10, observedAt: first}
	before := ProcessUsageSample{TakenAt: first, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, BornAt: first.Add(-time.Minute), Own: time.Second},
		11: {Parent: 10, Started: 11, BornAt: first.Add(-time.Second), Own: 800 * time.Millisecond},
	}}
	current := ProcessUsageSample{TakenAt: first.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, BornAt: first.Add(-time.Minute), Own: 1100 * time.Millisecond, Reaped: time.Second},
	}}
	view := View{
		Conversations: []Conversation{{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking}},
		cpuRoots:      map[Ref]cpuRoot{ref: root},
	}
	view.fillCPU(newCPUUsage(before, current), 4, func(Ref, cpuRoot) bool { return true })
	if row := view.Conversations[0]; row.CPUPercent != 30 || row.CPUAgentPercent != 10 {
		t.Errorf("CPU = %d%% with the agent at %d%%, want 30%% with the finished child and 10%% without it", row.CPUPercent, row.CPUAgentPercent)
	}

	view.Conversations[0].CPUPercent, view.Conversations[0].CPUAgentPercent = 0, 0
	view.fillCPU(newCPUUsage(ProcessUsageSample{}, current), 4, func(Ref, cpuRoot) bool { return true })
	if row := view.Conversations[0]; row.CPUPercent != 0 || row.CPUAgentPercent != 0 {
		t.Errorf("first reading CPU = %d%% with the agent at %d%%, want neither", row.CPUPercent, row.CPUAgentPercent)
	}
}

func TestView_AgentFigureUsesTheRootsOwnTimeWithoutReapedCounters(t *testing.T) {
	ref := Ref{Tool: ToolClaude, ID: "session"}
	first := time.Unix(10, 0)
	born := first.Add(-time.Minute)
	before := ProcessUsageSample{TakenAt: first, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, BornAt: born, Own: time.Second},
		11: {Parent: 10, Started: 11, BornAt: born, Own: time.Second},
	}}
	current := ProcessUsageSample{TakenAt: first.Add(time.Second), Processes: map[int]ProcessUsageReading{
		10: {Started: 10, BornAt: born, Own: 1200 * time.Millisecond},
		11: {Parent: 10, Started: 11, BornAt: born, Own: 2500 * time.Millisecond},
	}}
	view := View{
		Conversations: []Conversation{{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking}},
		cpuRoots:      map[Ref]cpuRoot{ref: {pid: 10, observedAt: first}},
	}
	view.fillCPU(newCPUUsage(before, current), 4, func(Ref, cpuRoot) bool { return true })
	if row := view.Conversations[0]; row.CPUPercent != 170 || row.CPUAgentPercent != 20 {
		t.Errorf("CPU = %d%% with the agent at %d%%, want 170%% and 20%%", row.CPUPercent, row.CPUAgentPercent)
	}
}

func TestView_TotalIsNeverBelowARowWhenAnotherTreeLosesAnOrphan(t *testing.T) {
	busy := Ref{Tool: ToolClaude, ID: "busy"}
	orphaned := Ref{Tool: ToolClaude, ID: "orphaned"}
	first := time.Unix(100, 0)
	born := first.Add(-time.Minute)
	// Process 22 leaves its tree when 21 exits, so its earlier time is subtracted and never reaped by 20.
	before := ProcessUsageSample{TakenAt: first, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, BornAt: born, Own: time.Second},
		20: {Started: 20, BornAt: born, Own: time.Second},
		21: {Parent: 20, Started: 21, BornAt: born, Own: 100 * time.Millisecond},
		22: {Parent: 21, Started: 22, BornAt: born, Own: 2 * time.Second},
	}}
	current := ProcessUsageSample{TakenAt: first.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 10, BornAt: born, Own: 4 * time.Second},
		20: {Started: 20, BornAt: born, Own: 1100 * time.Millisecond, Reaped: 100 * time.Millisecond},
	}}
	view := View{
		Conversations: []Conversation{
			{Tool: busy.Tool, ID: busy.ID, Activity: ActivityWorking},
			{Tool: orphaned.Tool, ID: orphaned.ID, Activity: ActivityWorking},
		},
		cpuRoots: map[Ref]cpuRoot{busy: {pid: 10, observedAt: first}, orphaned: {pid: 20, observedAt: first}},
	}
	view.fillCPU(newCPUUsage(before, current), 8, func(Ref, cpuRoot) bool { return true })
	if row := view.Conversations[0]; row.CPUPercent != 300 || view.CPUTotalPercent < row.CPUPercent {
		t.Errorf("busy row = %d%%, total = %d%%, want a 300%% row and a total at least as large", row.CPUPercent, view.CPUTotalPercent)
	}
}

func TestView_SharedProcessStaysInTheTotalWhenAThreadStarts(t *testing.T) {
	first := Ref{Tool: ToolCodex, ID: "first"}
	second := Ref{Tool: ToolCodex, ID: "second"}
	root := cpuRoot{pid: 10, observedAt: time.Unix(3, 0)}
	view := View{
		Conversations: []Conversation{
			{Tool: first.Tool, ID: first.ID, Activity: ActivityWorking},
			{Tool: second.Tool, ID: second.ID, Activity: ActivityWorking},
		},
		cpuRoots: map[Ref]cpuRoot{first: root, second: root},
	}
	const percent = 50
	sample := ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{
		10: {BornAt: time.Unix(1, 0), Percent: percent},
	}}
	view.fillCPU(newCPUUsage(ProcessUsageSample{}, sample), 2, func(ref Ref, _ cpuRoot) bool { return ref == first })
	if view.CPUTotalPercent != percent {
		t.Errorf("total CPU = %d%%, want %d%%", view.CPUTotalPercent, percent)
	}
	for _, row := range view.Conversations {
		if row.CPUPercent != 0 {
			t.Errorf("%s claims %d%% of a shared process", row.ID, row.CPUPercent)
		}
	}
}

type cpuSampleProcesses struct {
	fakeProcesses
	read func() ProcessUsageSample
}

func (p cpuSampleProcesses) Usage(ProcessUsageSample) (ProcessUsageSample, error) {
	return p.read(), nil
}

func TestFillCPU_RequiresTwoSamplesForEachWorkingSession(t *testing.T) {
	now := time.Unix(100, 0)
	born := now.Add(-time.Minute)
	var samples int
	scanner := &Scanner{
		Now: func() time.Time { return now },
		Processes: cpuSampleProcesses{read: func() ProcessUsageSample {
			samples++
			return ProcessUsageSample{TakenAt: now, Processes: map[int]ProcessUsageReading{
				10: {Started: 10, BornAt: born, Own: time.Duration(samples) * time.Second},
				20: {Started: 20, BornAt: born, Own: time.Duration(samples) * time.Second},
			}}
		}},
	}
	first := Ref{Tool: ToolClaude, ID: "first"}
	second := Ref{Tool: ToolClaude, ID: "second"}
	viewOf := func(number uint64, refs ...Ref) View {
		view := View{cpuRead: number, cpuRoots: make(map[Ref]cpuRoot)}
		for _, ref := range refs {
			pid := 10
			if ref == second {
				pid = 20
			}
			view.cpuRoots[ref] = cpuRoot{pid: pid, observedAt: now}
			view.Conversations = append(view.Conversations, Conversation{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking})
		}
		return view
	}

	view := viewOf(1, first)
	scanner.FillCPU(&view)
	if row := view.Conversations[0]; row.CPUPercent != 0 {
		t.Errorf("first sample showed %d%%", row.CPUPercent)
	}
	now = now.Add(cpuSampleInterval)
	view = viewOf(2, first, second)
	scanner.FillCPU(&view)
	if first, second := view.Conversations[0].CPUPercent, view.Conversations[1].CPUPercent; first != 20 || second != 0 {
		t.Errorf("first working values = %d, %d, want 20, 0", first, second)
	}
	now = now.Add(cpuSampleInterval)
	view = viewOf(3, first, second)
	scanner.FillCPU(&view)
	if second := view.Conversations[1].CPUPercent; second != 20 {
		t.Errorf("second session's next sample = %d%%, want 20%%", second)
	}
}

func TestFillCPU_RejectsReusedPIDAndKeepsNewerScanState(t *testing.T) {
	now := time.Unix(100, 0)
	scanner := &Scanner{
		Now: func() time.Time { return now },
		Processes: cpuSampleProcesses{read: func() ProcessUsageSample {
			return ProcessUsageSample{TakenAt: now, Instant: true, Processes: map[int]ProcessUsageReading{
				10: {BornAt: now.Add(-time.Second), Percent: 30},
			}}
		}},
	}
	ref := Ref{Tool: ToolClaude, ID: "working"}
	row := Conversation{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking}
	current := View{
		cpuRead: 2, Conversations: []Conversation{row},
		cpuRoots: map[Ref]cpuRoot{ref: {pid: 10, observedAt: now.Add(-2 * time.Second)}},
	}
	scanner.FillCPU(&current)
	if current.CPUTotalPercent != 0 || current.Conversations[0].CPUPercent != 0 {
		t.Errorf("cached proof included a process born after the read: %+v", current.Conversations)
	}
	current.cpuRead = 3
	second := Ref{Tool: ToolClaude, ID: "second"}
	now = now.Add(cpuRetryInterval)
	current.cpuRoots[ref] = cpuRoot{pid: 10, observedAt: now}
	current.cpuRoots[second] = current.cpuRoots[ref]
	scanner.FillCPU(&current)
	older := View{cpuRead: 2, Conversations: []Conversation{row}, cpuRoots: map[Ref]cpuRoot{ref: current.cpuRoots[ref]}}
	scanner.FillCPU(&older)
	if older.CPURefreshSeconds != 5 || older.Conversations[0].CPUPercent != 0 || older.CPUTotalPercent != 0 {
		t.Errorf("superseded scan attributed a newer shared sample: %+v", older)
	}
	idle := View{cpuRead: 1}
	scanner.FillCPU(&idle)
	if scanner.CPUStamp() == "" || idle.CPURefreshSeconds != 5 {
		t.Error("the older response or server stopped polling while a newer scan was working")
	}
}

func TestScan_UsesOnlyTheCodexWriterForCPU(t *testing.T) {
	for _, tc := range []struct {
		name string
		pids string
		want int
	}{
		{"writer then reader", "p10\nccodex\nnLOCK\np20\nctail\nnLOCK", 1},
		{"reader then writer", "p20\nctail\nnLOCK\np10\nccodex\nnLOCK", 1},
		{"reader only", "p20\nctail\nnLOCK", 0},
		{"two Codex processes", "p10\nccodex\nnLOCK\np30\nccodex\nnLOCK", 0},
		{"repeated writer descriptor", "p10\nccodex\nnLOCK\nnLOCK", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rollout string
			scanner, stores := testScanner(t, func(ctx context.Context, db, query string) ([]json.RawMessage, error) {
				return fakeStores(t, map[string]string{"state_5.sqlite|FROM threads": lines([]obj{{"id": idCache, "cwd": "/repo", "created_at_ms": 1762500000000, "updated_at_ms": 1762510000000, "originator": "codex-tui", "source": "cli", "name": "Running", "rollout_path": rollout}})})(ctx, db, query)
			}, nil)
			rollout = filepath.Join(stores.CodexDir, "sessions", "rollout.jsonl")
			lock := filepath.Join(stores.CodexDir, "thread-writer-locks", idCache+".lock")
			write(t, lock, "")
			write(t, filepath.Join(stores.CodexDir, "state_5.sqlite"), "")
			write(t, rollout, lines(obj{"type": "event_msg", "payload": obj{"type": "task_started"}}))
			held := parseHolders(strings.ReplaceAll(tc.pids, "LOCK", lock), map[string]string{lock: lock})
			born := time.Unix(1, 0)
			scanner.Processes = cpuSampleProcesses{fakeProcesses: fakeProcesses{held: held}, read: func() ProcessUsageSample {
				return ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{10: {BornAt: born, Percent: 1, codex: true}, 20: {BornAt: born, Percent: 88}, 30: {BornAt: born, Percent: 5, codex: true}}}
			}}
			view := scanner.Scan(context.Background(), ScanOptions{CPU: true})
			scanner.FillCPU(&view)
			row := byID(t, view, idCache)
			if tc.want == 0 && view.CPURefreshSeconds != 30 {
				t.Errorf("unverified reader refreshes after %d seconds", view.CPURefreshSeconds)
			}
			if held[lock] == 0 {
				reply := Open(context.Background(), row, scanner.Processes, nil)
				if reply.Opened || reply.Command != "" {
					t.Errorf("ambiguous holder offered to open a second session: %+v", reply)
				}
			}
			if !row.Live || row.CPUPercent != tc.want || view.CPUTotalPercent != tc.want {
				t.Errorf("live=%v row CPU=%d total CPU=%d, want live and %d%%", row.Live, row.CPUPercent, view.CPUTotalPercent, tc.want)
			}
		})
	}
}

type failingCPUProcesses struct {
	fakeProcesses
	attempts int
}

func (p *failingCPUProcesses) Usage(ProcessUsageSample) (ProcessUsageSample, error) {
	p.attempts++
	if p.attempts == 1 {
		return ProcessUsageSample{}, errors.New("process table unavailable")
	}
	return ProcessUsageSample{Instant: true, Processes: map[int]ProcessUsageReading{10: {BornAt: time.Unix(1, 0), Percent: 25}}}, nil
}

func TestFillCPU_FailedSampleFallsBackAndRetries(t *testing.T) {
	now := time.Unix(155, 0)
	processes := &failingCPUProcesses{}
	s := Scanner{Now: func() time.Time { return now }, Processes: processes}
	scan := func() View {
		v := View{cpuRoots: map[Ref]cpuRoot{{Tool: ToolClaude, ID: "busy"}: {pid: 10, observedAt: now}}}
		s.FillCPU(&v)
		return v
	}
	if v := scan(); v.CPURefreshSeconds != 30 || v.CPUTotalPercent != 0 {
		t.Errorf("failed sample = %+v", v)
	}
	stamp := s.CPUStamp()
	now = now.Add(5 * time.Second)
	if v := scan(); v.CPURefreshSeconds != 30 || processes.attempts != 1 || s.CPUStamp() != stamp {
		t.Errorf("fast retry at five seconds: sampling %v, attempts %d", v.CPURefreshSeconds, processes.attempts)
	}
	now = now.Add(20 * time.Second)
	if s.CPUStamp() != stamp {
		t.Error("retry tag changed at a wall-clock boundary before its deadline")
	}
	now = now.Add(5 * time.Second)
	if s.CPUStamp() == stamp {
		t.Error("unchanged ETag would prevent retry")
	}
	if v := scan(); v.CPURefreshSeconds != 5 || v.CPUTotalPercent != 25 || processes.attempts != 2 {
		t.Errorf("recovered sampling=%v total=%d attempts=%d", v.CPURefreshSeconds, v.CPUTotalPercent, processes.attempts)
	}
}

func TestFillCPU_RetriesRoundedMacBirthWhenOwnershipCanBeReadAgain(t *testing.T) {
	for _, tc := range []struct {
		tool     Tool
		interval int
	}{{ToolClaude, 5}, {ToolCodex, 30}} {
		t.Run(string(tc.tool), func(t *testing.T) {
			now := time.Unix(120, 500000000)
			bound := now.Truncate(time.Second).Add(time.Second - time.Nanosecond)
			scanner := Scanner{Now: func() time.Time { return now }, Processes: cpuSampleProcesses{read: func() ProcessUsageSample {
				return ProcessUsageSample{TakenAt: now, Instant: true, Processes: map[int]ProcessUsageReading{10: {BornAt: bound, Percent: 80, codex: tc.tool == ToolCodex}}}
			}}}
			scan := func(observedAt time.Time) View {
				v := View{cpuRoots: map[Ref]cpuRoot{{Tool: tc.tool, ID: "busy"}: {pid: 10, observedAt: observedAt, codex: tc.tool == ToolCodex}}}
				scanner.FillCPU(&v)
				return v
			}
			if view := scan(now); view.CPURefreshSeconds != tc.interval || view.CPUTotalPercent != 0 {
				t.Errorf("first sample: refresh %d, total %d", view.CPURefreshSeconds, view.CPUTotalPercent)
			}
			firstObservation := now
			now = now.Add(time.Duration(tc.interval) * time.Second)
			if tc.tool == ToolCodex {
				if view := scan(firstObservation); view.CPURefreshSeconds != 30 || view.CPUTotalPercent != 0 {
					t.Errorf("cached lock observation: refresh %d, total %d", view.CPURefreshSeconds, view.CPUTotalPercent)
				}
				now = now.Add(30 * time.Second)
			}
			if view := scan(now); view.CPURefreshSeconds != 5 || view.CPUTotalPercent != 80 {
				t.Errorf("confirmed sample: refresh %d, total %d", view.CPURefreshSeconds, view.CPUTotalPercent)
			}
		})
	}
}

func TestFillCPU_WaitsForAFreshPairAfterALongGap(t *testing.T) {
	now := time.Unix(100, 0)
	var samples int
	scanner := &Scanner{
		Now: func() time.Time { return now },
		Processes: cpuSampleProcesses{read: func() ProcessUsageSample {
			samples++
			return ProcessUsageSample{TakenAt: now, Processes: map[int]ProcessUsageReading{
				10: {Started: 10, BornAt: time.Unix(1, 0), Own: time.Duration(samples) * time.Second},
			}}
		}},
	}
	ref := Ref{Tool: ToolClaude, ID: "working"}
	var read uint64
	scan := func() View {
		read++
		view := View{
			cpuRead: read, cpuRoots: map[Ref]cpuRoot{ref: {pid: 10, observedAt: now}},
			Conversations: []Conversation{{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking}},
		}
		scanner.FillCPU(&view)
		return view
	}
	scan()
	now = now.Add(cpuSampleInterval)
	if view := scan(); view.CPUTotalPercent != 20 {
		t.Fatalf("paired sample = %d%%, want 20%%", view.CPUTotalPercent)
	}
	now = now.Add(time.Minute)
	if view := scan(); view.CPUTotalPercent != 0 || view.Conversations[0].CPUPercent != 0 {
		t.Errorf("sample after a minute's gap = %d%%, want none until a fresh pair", view.CPUTotalPercent)
	}
	now = now.Add(cpuSampleInterval)
	if view := scan(); view.CPUTotalPercent != 20 {
		t.Errorf("fresh pair = %d%%, want 20%%", view.CPUTotalPercent)
	}
}

func TestFillCPU_NewSessionEndsTheRetryWait(t *testing.T) {
	now := time.Unix(100, 0)
	scanner := &Scanner{
		Now: func() time.Time { return now },
		Processes: cpuSampleProcesses{read: func() ProcessUsageSample {
			return ProcessUsageSample{TakenAt: now, Instant: true, Processes: map[int]ProcessUsageReading{
				20: {BornAt: time.Unix(1, 0), Percent: 40},
			}}
		}},
	}
	gone := Ref{Tool: ToolClaude, ID: "gone"}
	started := Ref{Tool: ToolClaude, ID: "started"}
	view := View{cpuRead: 1, cpuRoots: map[Ref]cpuRoot{gone: {pid: 10, observedAt: now}}}
	scanner.FillCPU(&view)
	if view.CPURefreshSeconds != 30 {
		t.Fatalf("unobserved session refresh = %d, want 30", view.CPURefreshSeconds)
	}
	now = now.Add(cpuSampleInterval)
	view = View{
		cpuRead: 2, cpuRoots: map[Ref]cpuRoot{gone: {pid: 10, observedAt: now}, started: {pid: 20, observedAt: now}},
		Conversations: []Conversation{{Tool: started.Tool, ID: started.ID, Activity: ActivityWorking}},
	}
	scanner.FillCPU(&view)
	if view.CPURefreshSeconds != 5 || view.Conversations[0].CPUPercent != 40 {
		t.Errorf("new working session: refresh %d, CPU %d%%, want 5 and 40%%", view.CPURefreshSeconds, view.Conversations[0].CPUPercent)
	}
}

func TestFillCPU_LateViewTakesTheCachedSample(t *testing.T) {
	now := time.Unix(100, 0)
	var samples int
	scanner := &Scanner{
		Now: func() time.Time { return now },
		Processes: cpuSampleProcesses{read: func() ProcessUsageSample {
			samples++
			return ProcessUsageSample{TakenAt: now, Instant: true, Processes: map[int]ProcessUsageReading{
				10: {BornAt: time.Unix(1, 0), Percent: 30},
			}}
		}},
	}
	ref := Ref{Tool: ToolClaude, ID: "working"}
	viewOf := func(read uint64) View {
		return View{
			cpuRead: read, cpuRoots: map[Ref]cpuRoot{ref: {pid: 10, observedAt: now}},
			Conversations: []Conversation{{Tool: ref.Tool, ID: ref.ID, Activity: ActivityWorking}},
		}
	}
	newer, late := viewOf(2), viewOf(1)
	scanner.FillCPU(&newer)
	scanner.FillCPU(&late)
	if late.CPUTotalPercent != 30 || late.Conversations[0].CPUPercent != 30 || samples != 1 {
		t.Errorf("late view = %d%% total, %d%% row after %d samples, want 30%% from one sample", late.CPUTotalPercent, late.Conversations[0].CPUPercent, samples)
	}
}
