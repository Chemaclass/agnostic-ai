package conversations

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func readSystemProcessUsage(_ ProcessUsageSample) (ProcessUsageSample, error) {
	out, err := ps("-axo", "pid=,ppid=,pcpu=,lstart=,comm=")
	if err != nil {
		return ProcessUsageSample{}, err
	}
	return ProcessUsageSample{TakenAt: time.Now(), Instant: true, Processes: parseDarwinProcessUsage(out)}, nil
}

func parseDarwinProcessUsage(out string) map[int]ProcessUsageReading {
	processes := map[int]ProcessUsageReading{}
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		percent, cpuErr := strconv.ParseFloat(fields[2], 64)
		if pidErr != nil || parentErr != nil || cpuErr != nil || pid <= 0 || parent < 0 || percent < 0 || math.IsNaN(percent) || math.IsInf(percent, 0) {
			continue
		}
		start, err := time.Parse(lstartLayout, strings.Join(fields[3:8], " "))
		if err != nil || start.Unix() <= 0 {
			continue
		}
		// ps prints whole seconds. A PID may have been born late in its displayed second.
		processes[pid] = ProcessUsageReading{
			codex:  filepath.Base(strings.Join(fields[8:], " ")) == "codex",
			Parent: parent, Percent: percent, Started: uint64(start.Unix()), BornAt: start.Add(time.Second - time.Nanosecond),
		}
	}
	return processes
}
