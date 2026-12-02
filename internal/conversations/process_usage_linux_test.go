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

	sample, err := readLinuxProcessUsage(root, 100)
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
	sample, err := readLinuxProcessUsage(root, 100)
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

func TestRecheckLinuxUsage_DoesNotCountAReapedChildTwice(t *testing.T) {
	const parentPID, childPID = 20, 10
	at := time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC)
	before := ProcessUsageSample{TakenAt: at, ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		parentPID: {Started: 1}, childPID: {Parent: parentPID, Started: 2, Own: 400 * time.Millisecond},
	}}
	current := ProcessUsageSample{TakenAt: at.Add(time.Second), ReapsChildren: true, Processes: map[int]ProcessUsageReading{
		parentPID: {Started: 1, Reaped: time.Second}, childPID: {Parent: parentPID, Started: 2, Own: time.Second},
	}}
	recheckLinuxUsage(current.Processes, []int{childPID, parentPID}, func(pid int) (ProcessUsageReading, bool) {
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
	recheckLinuxUsage(processes, []int{10, 11, 12, 13, 15, 20, 21, 30}, func(pid int) (ProcessUsageReading, bool) {
		rechecked++
		switch pid {
		case 10:
			return ProcessUsageReading{Parent: 20, Started: 4}, true
		case 12:
			return processes[pid], true
		case 13:
			return ProcessUsageReading{Parent: 1, Started: 2}, true
		default:
			t.Errorf("unexpected stat reread for PID %d", pid)
			return ProcessUsageReading{}, false
		}
	})
	if rechecked != 3 {
		t.Errorf("stat rereads = %d, want the three earlier children of the reaping process", rechecked)
	}
	for _, stale := range []int{10, 11, 13} {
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
	sample, err := readSystemProcessUsage()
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
