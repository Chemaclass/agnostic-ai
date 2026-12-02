package conversations

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseLinuxProcessUsage_ReadsCountersAfterTheWholeCommand(t *testing.T) {
	raw := linuxProcessStat(123, "a strange ) command (with spaces)", 42, 18, 12, 4, 3, 5600)
	got, ok := parseLinuxProcessUsage(raw, 250)
	want := ProcessUsageReading{Parent: 42, Started: 5600, Own: 120 * time.Millisecond, Reaped: 28 * time.Millisecond}
	if !ok || got != want {
		t.Errorf("process reading = %+v, %v, want %+v", got, ok, want)
	}
}

func TestLinuxCPU_RecognizesCodexWithoutExternalCommands(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	rate, err := linuxClockTicks()
	if err != nil || rate == 0 {
		t.Fatalf("clock ticks = %d, %v", rate, err)
	}
	sample, ok := parseLinuxProcessUsage(linuxProcessStat(123, "codex", 42, 18, 12, 4, 3, 5600), rate)
	if !ok || !sample.codex {
		t.Errorf("Codex usage reading = %+v, %v", sample, ok)
	}
}

func TestParseLinuxProcessUsage_RejectsInvalidCounters(t *testing.T) {
	for _, line := range []string{
		"123 (no remaining fields)",
		"123 (short) S 42 2 3",
		linuxProcessStat(123, "bad parent", -1, 1, 2, 3, 4, 5),
		linuxProcessStat(123, "bad own CPU time", 42, -1, 2, 3, 4, 5),
		linuxProcessStat(123, "bad reaped CPU time", 42, 1, 2, -3, 4, 5),
		strings.Replace(linuxProcessStat(123, "dead", 42, 1, 2, 3, 4, 5), ") S ", ") X ", 1),
	} {
		if got, ok := parseLinuxProcessUsage(line, 100); ok {
			t.Errorf("parsed invalid line %q as %+v", line, got)
		}
	}
}

func TestReadLinuxProcessUsage_SkipsProcessesItCannotRead(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "stat"), "cpu 1 2 3\ncpu0 1 2 3\ncpu2 1 2 3\nintr 12\n")
	for _, pid := range []int{20, 42, 66, 77} {
		if err := os.Mkdir(filepath.Join(root, strconv.Itoa(pid)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "20", "stat"), linuxProcessStat(20, "can read", 1, 1, 2, 3, 4, 5))
	write(t, filepath.Join(root, "42", "stat"), "invalid input")
	write(t, filepath.Join(root, "77", "stat"), linuxProcessStat(77, "restricted", 1, 1, 2, 3, 4, 5))
	want := 2
	if os.Geteuid() != 0 {
		restricted := filepath.Join(root, "77")
		if err := os.Chmod(restricted, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(restricted, 0o700) })
		want = 1
	}

	sample, err := readLinuxProcessUsage(root, 100, ProcessUsageSample{})
	if sample.Cores != 2 {
		t.Errorf("machine cores = %d, want 2", sample.Cores)
	}
	if err != nil {
		t.Fatal(err)
	}
	if sample.Instant || !sample.ReapsChildren || sample.TakenAt.IsZero() || len(sample.Processes) != want || sample.Processes[20].Parent != 1 {
		t.Errorf("process sample = %+v, want only the %d readable processes", sample, want)
	}
	if got := sample.Processes[20].BornAt; !got.IsZero() {
		t.Errorf("birth = %v, want unknown without /proc uptime", got)
	}
}

func TestReadLinuxProcessUsage_BoundsBirthFromUptimeAndStartTicks(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "uptime"), "120.25 420.00\n")
	write(t, filepath.Join(root, "20", "stat"), linuxProcessStat(20, "worker", 1, 1, 2, 3, 4, 123))
	before := time.Now()
	sample, err := readLinuxProcessUsage(root, 100, ProcessUsageSample{})
	after := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	const offset = -120250*time.Millisecond + 1230*time.Millisecond + 10*time.Millisecond
	if got := sample.Processes[20].BornAt; got.Before(before.Add(offset)) || got.After(after.Add(offset)) {
		t.Errorf("birth = %v, want the process's latest birth from the uptime read", got)
	}
}

func TestLatestLinuxBoot_UsesTheClockWhenProcHasNoUptime(t *testing.T) {
	root := t.TempDir()
	want := time.Date(2026, time.December, 1, 15, 0, 0, 0, time.UTC)
	if got := latestLinuxBoot(root, func() time.Time { return want }); got != want {
		t.Errorf("boot time = %v, want the clock's %v", got, want)
	}
}

func TestRecheckLinuxUsage_DetectsAChildReapedAfterItsParentWasSampled(t *testing.T) {
	at := time.Unix(100, 0)
	before := ProcessUsageSample{TakenAt: at, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 1}, 11: {Parent: 10, Started: 2, Own: time.Minute},
	}}
	current := ProcessUsageSample{TakenAt: at.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 1},
	}}
	credited := ProcessUsageReading{Started: 1, Reaped: time.Minute}
	recheckLinuxUsage(before.Processes, current.Processes, []int{10}, func(pid int) (ProcessUsageReading, bool) {
		if pid != 10 {
			t.Errorf("reread PID %d, want the parent", pid)
		}
		return credited, true
	})
	next := ProcessUsageSample{TakenAt: at.Add(2 * time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{10: credited}}
	if percent, known := newCPUUsage(current, next).percent([]int{10}); !known || percent != 0 {
		t.Errorf("idle interval = %v%%, %t, want 0%%", percent, known)
	}
}

func TestRecheckLinuxUsage_ExcludesAnIntervalWhenASecondChildIsReapedDuringRecheck(t *testing.T) {
	at := time.Unix(100, 0)
	before := ProcessUsageSample{TakenAt: at, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 1}, 11: {Parent: 10, Started: 2, Own: time.Second}, 12: {Parent: 10, Started: 3, Own: time.Minute},
	}}
	current := ProcessUsageSample{TakenAt: at.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: {Started: 1}, 12: before.Processes[12],
	}}
	final := ProcessUsageReading{Started: 1, Reaped: time.Minute + time.Second}
	parents := 0
	recheckLinuxUsage(before.Processes, current.Processes, []int{10, 12}, func(pid int) (ProcessUsageReading, bool) {
		if pid != 10 {
			return ProcessUsageReading{}, false
		}
		parents++
		if parents == 1 {
			return ProcessUsageReading{Started: 1, Reaped: time.Second}, true
		}
		return final, true
	})
	next := ProcessUsageSample{TakenAt: at.Add(2 * time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{10: final}}
	current.Processes[20] = ProcessUsageReading{Started: 4}
	next.Processes[20] = ProcessUsageReading{Started: 4, Own: 500 * time.Millisecond}
	if percent, known := newCPUUsage(current, next).percent([]int{10, 20}); !known || percent != 50 {
		t.Errorf("unrelated working session = %v%%, %t, want 50%%", percent, known)
	}
	if percent, _ := newCPUUsage(current, next).percent([]int{10}); percent != 0 {
		t.Errorf("idle interval = %v%% after sibling exit, want 0%%", percent)
	}
}

func TestRecheckLinuxUsage_KeepsTheBaselineWhenASubreaperAdoptsAGrandchild(t *testing.T) {
	at := time.Unix(100, 0)
	parent := ProcessUsageReading{Started: 1, Reaped: time.Second}
	grandchild := ProcessUsageReading{Parent: 11, Started: 3, Own: time.Minute}
	before := ProcessUsageSample{TakenAt: at, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		10: parent, 11: {Parent: 10, Started: 2}, 12: grandchild,
	}}
	recheckLinuxUsage(nil, before.Processes, []int{12, 11, 10}, func(pid int) (ProcessUsageReading, bool) {
		if pid == 10 {
			return parent, true
		}
		return ProcessUsageReading{}, false
	})
	grandchild.Parent = 10
	next := ProcessUsageSample{TakenAt: at.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{10: parent, 12: grandchild}}
	if percent, _ := newCPUUsage(before, next).percent([]int{10}); percent != 0 {
		t.Errorf("idle tree after adoption = %v%%, want 0%%", percent)
	}
}

func TestRecheckLinuxUsage_DoesNotCountAReapedChildTwice(t *testing.T) {
	const parentPID, childPID = 20, 10
	at := time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC)
	before := ProcessUsageSample{TakenAt: at, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		parentPID: {Started: 1}, childPID: {Parent: parentPID, Started: 2, Own: 400 * time.Millisecond},
	}}
	current := ProcessUsageSample{TakenAt: at.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		parentPID: {Started: 1, Reaped: time.Second}, childPID: {Parent: parentPID, Started: 2, Own: time.Second},
	}}
	recheckLinuxUsage(before.Processes, current.Processes, []int{childPID, parentPID}, func(pid int) (ProcessUsageReading, bool) {
		if pid == parentPID {
			return current.Processes[parentPID], true
		}
		if pid != childPID {
			t.Errorf("unexpected stat reread for PID %d", pid)
		}
		return ProcessUsageReading{}, false
	})
	if got, known := newCPUUsage(before, current).percent([]int{parentPID}); !known || got != 60 {
		t.Errorf("CPU = %v, %v, want 60 percent from the child's last 600ms", got, known)
	}
}

func TestRecheckLinuxUsage_KeepsStableProcessesAndDiscardsStaleBranches(t *testing.T) {
	processes := map[int]ProcessUsageReading{
		20: {Started: 1, Reaped: time.Second},
		30: {Started: 1},
		10: {Parent: 20, Started: 2},
		11: {Parent: 10, Started: 3},
		12: {Parent: 20, Started: 2},
		13: {Parent: 20, Started: 2},
		15: {Parent: 30, Started: 2},
		21: {Parent: 20, Started: 2},
	}
	rechecked := 0
	recheckLinuxUsage(nil, processes, []int{10, 11, 12, 13, 15, 20, 21, 30}, func(pid int) (ProcessUsageReading, bool) {
		rechecked++
		switch pid {
		case 10:
			return ProcessUsageReading{Parent: 20, Started: 4}, true
		case 20:
			return processes[pid], true
		case 12:
			return processes[pid], true
		case 13:
			return ProcessUsageReading{Parent: 1, Started: 2}, true
		default:
			t.Errorf("unexpected stat reread for PID %d", pid)
			return ProcessUsageReading{}, false
		}
	})
	if rechecked != 4 {
		t.Errorf("stat rereads = %d, want the three earlier children and their reaping parent", rechecked)
	}
	if detached := processes[11]; detached.Parent != 0 || !detached.incomplete || detached.Started != 3 {
		t.Errorf("dropped branch descendant = %+v, want retained counters with uncertain ownership", detached)
	}
	for _, stale := range []int{10, 13} {
		if _, ok := processes[stale]; ok {
			t.Errorf("stale PID %d remained in the sample", stale)
		}
	}
	for _, kept := range []int{12, 15, 20, 21, 30} {
		if _, ok := processes[kept]; !ok {
			t.Errorf("PID %d was removed from the sample", kept)
		}
	}
}

func TestReadSystemProcessUsage_ReadsTheCurrentLinuxProcess(t *testing.T) {
	sample, err := readSystemProcessUsage(ProcessUsageSample{})
	if err != nil {
		t.Fatal(err)
	}
	process, ok := sample.Processes[os.Getpid()]
	if sample.Instant || !sample.ReapsChildren || sample.TakenAt.IsZero() || !ok || process.Parent != os.Getppid() ||
		process.Started == 0 || process.BornAt.IsZero() || process.BornAt.After(sample.TakenAt.Add(100*time.Millisecond)) {
		t.Errorf("current process reading = %+v, %v, sampled at %v", process, ok, sample.TakenAt)
	}
}

func linuxProcessStat(pid int, command string, parent, ownUser, ownSystem, childUser, childSystem, start int) string {
	return fmt.Sprintf("%d (%s) S %d 2 3 4 5 6 7 8 9 10 %d %d %d %d 18 19 20 21 %d 23 24\n",
		pid, command, parent, ownUser, ownSystem, childUser, childSystem, start)
}
