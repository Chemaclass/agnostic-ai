package conversations

import "time"

// ProcessUsageSample records either immediate percentages or counters measured together.
type ProcessUsageSample struct {
	Cores         int
	TakenAt       time.Time
	Instant       bool
	ReapsChildren bool
	Processes     map[int]ProcessUsageReading
}

type ProcessUsageReading struct {
	Parent      int
	Started     uint64
	BornAt      time.Time
	Own, Reaped time.Duration
	Percent     float64
	incomplete  bool
	codex       bool
}

func (SystemProcesses) Usage(previous ProcessUsageSample) (ProcessUsageSample, error) {
	return readSystemProcessUsage(previous)
}

type cpuUsage struct {
	before, current                 ProcessUsageSample
	beforeChildren, currentChildren map[int][]int
	incomplete                      map[int]bool
}

func newCPUUsage(before, current ProcessUsageSample) cpuUsage {
	var incomplete map[int]bool
	if current.ReapsChildren {
		incomplete = incompleteRoots(before.Processes, current.Processes)
	}
	return cpuUsage{
		before: before, current: current, incomplete: incomplete,
		beforeChildren: usageChildren(before.Processes), currentChildren: usageChildren(current.Processes),
	}
}

func incompleteRoots(samples ...map[int]ProcessUsageReading) map[int]bool {
	var roots map[int]bool
	for _, processes := range samples {
		seen := map[int]bool{}
		for pid, reading := range processes {
			if !reading.incomplete {
				continue
			}
			if roots == nil {
				roots = map[int]bool{}
			}
			for pid > 0 && !seen[pid] {
				roots[pid], seen[pid] = true, true
				child := processes[pid]
				parent, ok := processes[child.Parent]
				if !ok || parent.Started > child.Started {
					break
				}
				pid = child.Parent
			}
		}
	}
	return roots
}

func (usage cpuUsage) percent(roots []int) (float64, bool) {
	if usage.current.Instant {
		tree := processUsageTree(usage.current.Processes, usage.currentChildren, roots)
		var percent float64
		for _, process := range tree {
			percent += process.Percent
		}
		return percent, len(tree) != 0
	}
	elapsed := usage.current.TakenAt.Sub(usage.before.TakenAt)
	if elapsed <= 0 || usage.before.TakenAt.IsZero() {
		return 0, false
	}
	stable := make([]int, 0, len(roots))
	available := make([]int, 0, len(roots))
	for _, root := range roots {
		if usage.incomplete[root] {
			continue
		}
		if reading := usage.current.Processes[root]; sameUsageProcess(usage.before.Processes[root], reading) {
			stable = append(stable, root)
			available = append(available, root)
		} else if usage.bornDuring(reading) {
			available = append(available, root)
		}
	}
	if len(available) == 0 {
		return 0, false
	}
	before := processUsageTree(usage.before.Processes, usage.beforeChildren, stable)
	current := processUsageTree(usage.current.Processes, usage.currentChildren, available)
	var delta float64
	if usage.current.ReapsChildren {
		delta = usage.reapedDelta(before, current)
	} else {
		for pid, reading := range current {
			if old := before[pid]; sameUsageProcess(old, reading) {
				delta += float64(max(0, reading.Own-old.Own))
			} else if usage.bornDuring(reading) {
				delta += float64(reading.Own)
			}
		}
	}
	return max(delta, 0) / float64(elapsed) * 100, true
}

// own is one process without its descendants or the children it reaped.
func (usage cpuUsage) own(pid int) (float64, bool) {
	reading, ok := usage.current.Processes[pid]
	if !ok {
		return 0, false
	}
	if usage.current.Instant {
		return reading.Percent, true
	}
	elapsed := usage.current.TakenAt.Sub(usage.before.TakenAt)
	if elapsed <= 0 || usage.before.TakenAt.IsZero() || usage.incomplete[pid] {
		return 0, false
	}
	spent := reading.Own
	if old := usage.before.Processes[pid]; sameUsageProcess(old, reading) {
		spent -= old.Own
	} else if !usage.bornDuring(reading) {
		return 0, false
	}
	return float64(max(spent, 0)) / float64(elapsed) * 100, true
}

func (usage cpuUsage) bornDuring(reading ProcessUsageReading) bool {
	return reading.BornAt.After(usage.before.TakenAt) && !reading.BornAt.After(usage.current.TakenAt)
}

func (usage cpuUsage) reapedDelta(before, current map[int]ProcessUsageReading) float64 {
	var delta float64
	for pid, reading := range current {
		delta += float64(reading.Own) + float64(reading.Reaped)
		if _, wasChild := before[pid]; !wasChild {
			if old := usage.before.Processes[pid]; sameUsageProcess(old, reading) {
				delta -= float64(old.Own) + float64(old.Reaped)
			}
		}
	}
	for pid, reading := range before {
		if _, remains := current[pid]; remains || !sameUsageProcess(reading, usage.current.Processes[pid]) {
			delta -= float64(reading.Own) + float64(reading.Reaped)
		}
	}
	return delta
}

func sameUsageProcess(a, b ProcessUsageReading) bool {
	return a.Started != 0 && a.Started == b.Started
}

func usageChildren(readings map[int]ProcessUsageReading) map[int][]int {
	children := make(map[int][]int)
	for pid, reading := range readings {
		parent := readings[reading.Parent]
		if parent.Started <= reading.Started {
			children[reading.Parent] = append(children[reading.Parent], pid)
		}
	}
	return children
}

func processUsageTree(readings map[int]ProcessUsageReading, children map[int][]int, roots []int) map[int]ProcessUsageReading {
	visiting := append([]int(nil), roots...)
	tree := make(map[int]ProcessUsageReading)
	for len(visiting) > 0 {
		pid := visiting[len(visiting)-1]
		visiting = visiting[:len(visiting)-1]
		reading, ok := readings[pid]
		if _, visited := tree[pid]; !ok || visited {
			continue
		}
		tree[pid] = reading
		visiting = append(visiting, children[pid]...)
	}
	return tree
}
