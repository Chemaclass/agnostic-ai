package conversations

import (
	"maps"
	"os"
	"testing"
	"time"
)

func TestParseDarwinProcessUsage_KeepsOnlyUsableSamples(t *testing.T) {
	const launched = "Wed Dec  2 17:00:00 2026"
	out := " 20 1 184.5 " + launched + " /Applications/Agent App/bin/codex\n 33 20 0.0 " + launched + " tail\nno row\n 99 20 NaN " + launched + " proc" +
		"\n 2 -1 1.0 " + launched + " proc\n 4 1 -3.1 " + launched + " proc\n 5 1 +Inf " + launched + " proc\n 6 1 1.0 Wed Dec 99 17:00:00 2026 proc\n"
	timeOfStart := time.Date(2026, time.December, 2, 17, 0, 0, 0, time.UTC)
	bornAt := timeOfStart.Add(time.Second - time.Nanosecond)
	want := map[int]ProcessUsageReading{
		20: {codex: true, Parent: 1, Percent: 184.5, Started: uint64(timeOfStart.Unix()), BornAt: bornAt},
		33: {Parent: 20, Started: uint64(timeOfStart.Unix()), BornAt: bornAt},
	}
	if got := parseDarwinProcessUsage(out); !maps.Equal(got, want) {
		t.Errorf("process readings = %+v, want %+v", got, want)
	}
}

func TestReadSystemProcessUsage_ReadsTheCurrentMacProcess(t *testing.T) {
	sample, err := readSystemProcessUsage(ProcessUsageSample{})
	if err != nil {
		t.Fatal(err)
	}
	process, ok := sample.Processes[os.Getpid()]
	if !sample.Instant || sample.ReapsChildren || sample.TakenAt.IsZero() || !ok || process.Parent != os.Getppid() ||
		process.Started == 0 || process.BornAt.IsZero() || process.BornAt.After(sample.TakenAt.Add(time.Second)) {
		t.Errorf("current process reading = %+v, %v, sampled at %v", process, ok, sample.TakenAt)
	}
}
