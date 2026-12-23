package conversations

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// linuxClaude is a running process, with its start as Claude Code on
// Linux saves it.
func linuxClaude(t *testing.T) ProcessRef {
	t.Helper()
	command := exec.Command("sleep", "60")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	})
	pid := command.Process.Pid
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		t.Fatal(err)
	}
	_, afterCommand, _ := strings.Cut(string(stat), ") ")
	return ProcessRef{PID: pid, ProcStart: strings.Fields(afterCommand)[19]}
}

func TestScan_ReadsWhetherALinuxClaudeSessionRuns(t *testing.T) {
	process := linuxClaude(t)
	cases := map[string]struct {
		procStart string
		live      bool
		activity  Activity
	}{
		"started then":                   {process.ProcStart, true, ActivityWorking},
		"a later process reused its pid": {"1", false, ""},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			scanner, stores := testScanner(t, noSQLite, SystemProcesses{})
			writeMarkedSession(t, stores, idSafari, "2026-11-07T11:00:00Z")
			writeLiveSessionFile(t, stores, strconv.Itoa(process.PID), tt.procStart, idSafari)

			row := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari)

			if row.Live != tt.live || row.Activity != tt.activity {
				t.Errorf("live = %v, activity = %q, want %v, %q", row.Live, row.Activity, tt.live, tt.activity)
			}
			if alive := (SystemProcesses{}).Alive(process.PID, tt.procStart); alive != tt.live {
				t.Errorf("alive = %v, want %v", alive, tt.live)
			}
		})
	}
}

func TestDelete_RefusesARunningLinuxClaudeSession(t *testing.T) {
	process := linuxClaude(t)
	scanner, stores, target, _ := deleteScanner(t, fakeProcesses{})
	writeLiveSessionFile(t, stores, strconv.Itoa(process.PID), process.ProcStart, idSafari)
	scanner.Processes = tableOnly{fakeProcesses{table: []ProcessInfo{{PID: process.PID, Started: started, Command: "claude"}}}}

	_, err := scanner.Delete(context.Background(), ToolClaude, idSafari, ScanOptions{})

	if refusal := deleteRefusal(t, err); refusal.Kind != DeleteRunning {
		t.Errorf("refusal = %+v", refusal)
	}
	assertFiles(t, target, true)
}

func TestCurrentSession_FindsALinuxClaudeSession(t *testing.T) {
	process := linuxClaude(t)
	_, stores := testScanner(t, noSQLite, fakeProcesses{})
	writeLiveSessionFile(t, stores, strconv.Itoa(process.PID), process.ProcStart, idParent)
	table := []ProcessInfo{
		{PID: 100, PPID: process.PID, Started: started, Command: "agnostic-ai"},
		{PID: process.PID, PPID: 1, Started: started, Command: "claude"},
	}

	ref, pid, err := CurrentSession(fakeProcesses{table: table}, stores, env(nil), 100)

	if err != nil || ref != (Ref{Tool: ToolClaude, ID: idParent}) || pid != process.PID {
		t.Errorf("ref = %+v pid %d err %v", ref, pid, err)
	}
}

func TestScan_OffersToStopALinuxClaudeSession(t *testing.T) {
	process := linuxClaude(t)
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{
		alive: map[int]bool{process.PID: true},
		table: []ProcessInfo{{PID: process.PID, PPID: 1, TTY: "/dev/pts/0", Started: started, Command: "claude"}},
	})
	writeMarkedSession(t, stores, idSafari, "2026-11-07T11:00:00Z")
	writeLiveSessionFile(t, stores, strconv.Itoa(process.PID), process.ProcStart, idSafari)

	row := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari)

	if row.Stoppable == nil || *row.Stoppable != process {
		t.Errorf("stoppable = %+v, want %+v", row.Stoppable, process)
	}
}
