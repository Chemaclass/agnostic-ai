package conversations

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const linuxProcRoot = "/proc"

var linuxClockRate struct {
	sync.Mutex
	ticksPerSecond uint32
}

func linuxClockTicks() (uint32, error) {
	linuxClockRate.Lock()
	defer linuxClockRate.Unlock()
	if linuxClockRate.ticksPerSecond > 0 {
		return linuxClockRate.ticksPerSecond, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "getconf", "CLK_TCK").Output()
	if err != nil {
		return 0, fmt.Errorf("getconf CLK_TCK: %w", err)
	}
	ticks, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse getconf CLK_TCK: %w", err)
	}
	if ticks == 0 {
		return 0, fmt.Errorf("getconf CLK_TCK: expected a positive clock rate, got %d", ticks)
	}
	linuxClockRate.ticksPerSecond = uint32(ticks)
	return linuxClockRate.ticksPerSecond, nil
}

func readSystemProcessUsage() (ProcessUsageSample, error) {
	ticksPerSecond, err := linuxClockTicks()
	if err != nil {
		return ProcessUsageSample{}, err
	}
	return readLinuxProcessUsage(linuxProcRoot, ticksPerSecond)
}

func readLinuxProcessUsage(root string, ticksPerSecond uint32) (ProcessUsageSample, error) {
	takenAt := time.Now()
	var bootClock func() time.Time
	if root == linuxProcRoot {
		bootClock = linuxBootFromClock
	}
	boot := latestLinuxBoot(root, bootClock)
	entries, err := os.ReadDir(root)
	if err != nil {
		return ProcessUsageSample{}, err
	}
	processes := make(map[int]ProcessUsageReading, len(entries))
	order := make([]int, 0, len(entries))
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || !entry.IsDir() {
			continue
		}
		if reading, ok := readLinuxUsageProcess(root, entry.Name(), ticksPerSecond); ok {
			if age, ok := processTickDuration(reading.Started, 0, ticksPerSecond); ok && !boot.IsZero() {
				tick := (time.Second + time.Duration(ticksPerSecond) - 1) / time.Duration(ticksPerSecond)
				reading.BornAt = boot.Add(age).Add(tick)
			}
			processes[pid] = reading
			order = append(order, pid)
		}
	}
	recheckLinuxUsage(processes, order, func(pid int) (ProcessUsageReading, bool) {
		return readLinuxUsageProcess(root, strconv.Itoa(pid), ticksPerSecond)
	})
	return ProcessUsageSample{TakenAt: takenAt, ReapsChildren: true, Processes: processes}, nil
}

func readLinuxUsageProcess(root, pid string, ticksPerSecond uint32) (ProcessUsageReading, bool) {
	stat, err := os.ReadFile(filepath.Join(root, pid, "stat"))
	if err != nil {
		return ProcessUsageReading{}, false
	}
	return parseLinuxProcessUsage(string(stat), ticksPerSecond)
}

func recheckLinuxUsage(processes map[int]ProcessUsageReading, order []int, read func(pid int) (ProcessUsageReading, bool)) {
	reapers := map[int]bool{}
	var stale []int
	for i := len(order) - 1; i >= 0; i-- {
		pid := order[i]
		reading := processes[pid]
		// A parent's later reading may already include a child that exited during this scan.
		if reapers[reading.Parent] && processes[reading.Parent].Started <= reading.Started {
			now, ok := read(pid)
			if !ok || !sameUsageProcess(reading, now) || reading.Parent != now.Parent {
				stale = append(stale, pid)
			}
		}
		if reading.Reaped > 0 {
			reapers[pid] = true
		}
	}
	if len(stale) == 0 {
		return
	}
	children := usageChildren(processes)
	for len(stale) > 0 {
		pid := stale[len(stale)-1]
		stale = stale[:len(stale)-1]
		if _, ok := processes[pid]; ok {
			delete(processes, pid)
			stale = append(stale, children[pid]...)
		}
	}
}

func latestLinuxBoot(root string, bootClock func() time.Time) time.Time {
	raw, err := os.ReadFile(filepath.Join(root, "uptime"))
	at := time.Now().UTC()
	if err != nil {
		if bootClock != nil {
			return bootClock()
		}
		return time.Time{}
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return time.Time{}
	}
	uptime, err := time.ParseDuration(fields[0] + "s")
	if err != nil || uptime < 0 {
		return time.Time{}
	}
	// Uptime is truncated, so subtracting it gives an upper bound on boot time.
	return at.Add(-uptime)
}

func linuxBootFromClock() time.Time {
	var uptime unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &uptime); err != nil {
		return time.Time{}
	}
	at := time.Now().UTC()
	elapsed := time.Duration(uptime.Nano())
	if elapsed < 0 {
		return time.Time{}
	}
	return at.Add(-elapsed)
}

func parseLinuxProcessUsage(stat string, ticksPerSecond uint32) (ProcessUsageReading, bool) {
	// The command name may itself contain spaces and closing parentheses.
	commandEnd := strings.LastIndex(stat, ") ")
	if commandEnd < 0 {
		return ProcessUsageReading{}, false
	}
	fields := strings.Fields(stat[commandEnd+2:])
	const (
		parentPID       = 1
		userTime        = 11
		systemTime      = 12
		childUserTime   = 13
		childSystemTime = 14
		startTime       = 19
	)
	if len(fields) <= startTime || fields[0] == "X" || fields[0] == "x" {
		return ProcessUsageReading{}, false
	}
	parent, parentErr := strconv.Atoi(fields[parentPID])
	ownUser, ownUserErr := strconv.ParseUint(fields[userTime], 10, 64)
	ownKernel, ownKernelErr := strconv.ParseUint(fields[systemTime], 10, 64)
	reapedUser, reapedUserErr := strconv.ParseUint(fields[childUserTime], 10, 64)
	reapedKernel, reapedKernelErr := strconv.ParseUint(fields[childSystemTime], 10, 64)
	started, startErr := strconv.ParseUint(fields[startTime], 10, 64)
	if parentErr != nil || parent < 0 || ownUserErr != nil || ownKernelErr != nil || reapedUserErr != nil || reapedKernelErr != nil || startErr != nil {
		return ProcessUsageReading{}, false
	}
	own, ownOK := processTickDuration(ownUser, ownKernel, ticksPerSecond)
	reaped, reapedOK := processTickDuration(reapedUser, reapedKernel, ticksPerSecond)
	return ProcessUsageReading{Parent: parent, Started: started, Own: own, Reaped: reaped}, ownOK && reapedOK
}

func processTickDuration(user, kernel uint64, ticksPerSecond uint32) (time.Duration, bool) {
	ticks, overflow := bits.Add64(user, kernel, 0)
	rate := uint64(ticksPerSecond)
	if overflow != 0 || rate == 0 || ticks/rate > uint64(math.MaxInt64)/uint64(time.Second) {
		return 0, false
	}
	whole := (ticks / rate) * uint64(time.Second)
	fraction := (ticks % rate) * uint64(time.Second) / rate
	total := whole + fraction
	return time.Duration(total), total <= math.MaxInt64
}
