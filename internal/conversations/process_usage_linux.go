package conversations

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	const atClktck = 17 // Linux ELF auxiliary vector clock ticks per second.
	auxv, _ := unix.Auxv()
	for _, pair := range auxv {
		if pair[0] == atClktck && pair[1] > 0 && pair[1] <= math.MaxUint32 {
			linuxClockRate.ticksPerSecond = uint32(pair[1])
			return linuxClockRate.ticksPerSecond, nil
		}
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

func readSystemProcessUsage(previous ProcessUsageSample) (ProcessUsageSample, error) {
	ticksPerSecond, err := linuxClockTicks()
	if err != nil {
		return ProcessUsageSample{}, err
	}
	return readLinuxProcessUsage(linuxProcRoot, ticksPerSecond, previous)
}

func readLinuxProcessUsage(root string, ticksPerSecond uint32, previous ProcessUsageSample) (ProcessUsageSample, error) {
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
	recheckLinuxUsage(previous.Processes, processes, order, func(pid int) (ProcessUsageReading, bool) {
		return readLinuxUsageProcess(root, strconv.Itoa(pid), ticksPerSecond)
	})
	return ProcessUsageSample{TakenAt: takenAt, ReapsChildren: true, Cores: linuxOnlineCPUs(root), Processes: processes}, nil
}

func linuxOnlineCPUs(root string) int {
	file, err := os.Open(filepath.Join(root, "stat"))
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()
	count := 0
	for lines := bufio.NewScanner(file); lines.Scan(); {
		name, _, _ := strings.Cut(lines.Text(), " ")
		id, cpu := strings.CutPrefix(name, "cpu")
		if !cpu {
			break
		}
		if _, err := strconv.Atoi(id); err == nil {
			count++
		}
	}
	return count
}

func readLinuxUsageProcess(root, pid string, ticksPerSecond uint32) (ProcessUsageReading, bool) {
	stat, err := os.ReadFile(filepath.Join(root, pid, "stat"))
	if err != nil {
		return ProcessUsageReading{}, false
	}
	return parseLinuxProcessUsage(string(stat), ticksPerSecond)
}

func recheckLinuxUsage(before, processes map[int]ProcessUsageReading, order []int, read func(pid int) (ProcessUsageReading, bool)) {
	// If a child vanished before its slot was read, the earlier parent reading may lack its reaped time.
	var parents []int
	for pid, old := range before {
		if !sameUsageProcess(old, processes[pid]) {
			parents = append(parents, old.Parent)
		}
	}
	refreshed := make(map[int]bool, len(parents))
	for len(parents) > 0 {
		pid := parents[len(parents)-1]
		parents = parents[:len(parents)-1]
		parent := processes[pid]
		if refreshed[pid] || !sameUsageProcess(before[pid], parent) {
			continue
		}
		refreshed[pid] = true
		now, ok := read(pid)
		if !ok || !sameUsageProcess(parent, now) {
			delete(processes, pid)
			parents = append(parents, parent.Parent)
			continue
		}
		now.BornAt = parent.BornAt
		processes[pid] = now
		order = append(order, pid)
	}
	reapers := map[int]bool{}
	var stale []int
	for _, pid := range slices.Backward(order) {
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
	// A child may exit between the parent read and the final child check.
	// Skip this tree across the uncertain sample if the reaped counter changed meanwhile.
	checked := map[int]bool{}
	for _, pid := range stale {
		parentPID := processes[pid].Parent
		if checked[parentPID] {
			continue
		}
		checked[parentPID] = true
		parent := processes[parentPID]
		now, ok := read(parentPID)
		if !ok || !sameUsageProcess(parent, now) || parent.Reaped != now.Reaped {
			parent.incomplete = true
			processes[parentPID] = parent
		}
	}
	children := usageChildren(processes)
	for _, pid := range stale {
		delete(processes, pid)
		// A subreaper may adopt the descendants; retain their counters for the next sample.
		for _, child := range children[pid] {
			if reading, ok := processes[child]; ok {
				reading.Parent, reading.incomplete = 0, true
				processes[child] = reading
			}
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

// linuxStatStartTime is where splitLinuxStat's fields hold the start.
const linuxStatStartTime = 19

// splitLinuxStat parts /proc/<pid>/stat into the command name, which may
// itself contain spaces and closing parentheses, and the fields after it.
func splitLinuxStat(stat string) (command string, fields []string) {
	commandEnd := strings.LastIndex(stat, ") ")
	if commandEnd < 0 {
		return "", nil
	}
	_, command, _ = strings.Cut(stat[:commandEnd], " (")
	return command, strings.Fields(stat[commandEnd+2:])
}

func parseLinuxProcessUsage(stat string, ticksPerSecond uint32) (ProcessUsageReading, bool) {
	command, fields := splitLinuxStat(stat)
	const (
		parentPID       = 1
		userTime        = 11
		systemTime      = 12
		childUserTime   = 13
		childSystemTime = 14
	)
	if len(fields) <= linuxStatStartTime || fields[0] == "X" || fields[0] == "x" {
		return ProcessUsageReading{}, false
	}
	parent, parentErr := strconv.Atoi(fields[parentPID])
	ownUser, ownUserErr := strconv.ParseUint(fields[userTime], 10, 64)
	ownKernel, ownKernelErr := strconv.ParseUint(fields[systemTime], 10, 64)
	reapedUser, reapedUserErr := strconv.ParseUint(fields[childUserTime], 10, 64)
	reapedKernel, reapedKernelErr := strconv.ParseUint(fields[childSystemTime], 10, 64)
	started, startErr := strconv.ParseUint(fields[linuxStatStartTime], 10, 64)
	if parentErr != nil || parent < 0 || ownUserErr != nil || ownKernelErr != nil || reapedUserErr != nil || reapedKernelErr != nil || startErr != nil {
		return ProcessUsageReading{}, false
	}
	own, ownOK := processTickDuration(ownUser, ownKernel, ticksPerSecond)
	reaped, reapedOK := processTickDuration(reapedUser, reapedKernel, ticksPerSecond)
	return ProcessUsageReading{Parent: parent, Started: started, Own: own, Reaped: reaped, codex: command == "codex"}, ownOK && reapedOK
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
