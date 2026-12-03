package conversations

import (
	"math"
	"math/bits"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const windowsFiletimeTick = 100 * time.Nanosecond

func readSystemProcessUsage(_ ProcessUsageSample) (ProcessUsageSample, error) {
	sample := ProcessUsageSample{TakenAt: time.Now(), Cores: int(windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS)), Processes: map[int]ProcessUsageReading{}}
	err := visitWindowsProcesses(func(entry *windows.ProcessEntry32) {
		times, runs := readWindowsProcessTimes(entry.ProcessID)
		if !runs || times.created == 0 {
			return
		}
		ticks, carry := bits.Add64(times.kernel, times.user, 0)
		if carry != 0 || ticks > uint64(math.MaxInt64/windowsFiletimeTick) {
			return
		}
		sample.Processes[int(entry.ProcessID)] = ProcessUsageReading{
			codex:  strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "codex.exe"),
			Parent: int(entry.ParentProcessID), Started: times.created, BornAt: windowsProcessBirth(times.created),
			Own: time.Duration(ticks) * windowsFiletimeTick,
		}
	})
	if err != nil {
		return ProcessUsageSample{}, err
	}
	return sample, nil
}

func windowsProcessBirth(ticks uint64) time.Time {
	const ticksPerSecond = uint64(time.Second / windowsFiletimeTick)
	seconds := int64(ticks/ticksPerSecond) - int64(unixEpochFiletime/ticksPerSecond)
	nanoseconds := int64(time.Duration(ticks%ticksPerSecond) * windowsFiletimeTick)
	return time.Unix(seconds, nanoseconds).UTC()
}
