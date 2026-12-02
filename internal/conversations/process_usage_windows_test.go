package conversations

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestReadSystemProcessUsage_ReadsWindowsCreationAndCPUTime(t *testing.T) {
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	ticks := func(value windows.Filetime) uint64 {
		return uint64(value.HighDateTime)<<32 | uint64(value.LowDateTime)
	}
	sample, err := readSystemProcessUsage(ProcessUsageSample{})
	if err != nil {
		t.Fatal(err)
	}
	if expected := int(windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS)); sample.Cores != expected || expected <= 0 {
		t.Errorf("logical cores = %d, want all %d active processors", sample.Cores, expected)
	}
	process, ok := sample.Processes[os.Getpid()]
	minimum := time.Duration(ticks(kernel)+ticks(user)) * 100
	bornAt := time.Unix(0, created.Nanoseconds()).UTC()
	if sample.Instant || sample.ReapsChildren || sample.TakenAt.IsZero() || !ok || process.Parent != os.Getppid() ||
		process.Started != ticks(created) || process.BornAt != bornAt || process.Own < minimum || process.Reaped != 0 {
		t.Errorf("current process reading = %+v, %v, want start %d at %v, CPU time at least %v", process, ok, ticks(created), bornAt, minimum)
	}
}
