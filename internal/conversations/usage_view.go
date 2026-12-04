package conversations

import (
	"maps"
	"math"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	cpuSampleInterval = 5 * time.Second
	cpuRetryInterval  = 30 * time.Second
	// An older previous sample would average over a hidden tab or a sleep.
	cpuPairMaxAge = 2 * cpuSampleInterval
)

type cpuUsageCache struct {
	at         time.Time
	retryAt    time.Time
	retryRoots map[Ref]int
	last       ProcessUsageSample
	usage      cpuUsage
	sampled    map[Ref]int
	ready      map[Ref]int
}

type cpuRoot struct {
	codex      bool
	pid        int
	observedAt time.Time
	helpers    []cpuRoot
}

func (cache cpuUsageCache) refreshSeconds() int {
	switch {
	case !cache.retryAt.IsZero():
		return int(cpuRetryInterval / time.Second)
	case !cache.at.IsZero():
		return int(cpuSampleInterval / time.Second)
	default:
		return 0
	}
}

func (s *Scanner) CPUStamp() string {
	s.cpuMu.Lock()
	defer s.cpuMu.Unlock()
	if !s.cpu.retryAt.IsZero() {
		deadline := s.cpu.retryAt
		return "retry/" + strconv.FormatInt(deadline.UnixNano(), 10) + "/" + strconv.FormatBool(!s.Now().Before(deadline))
	}
	if s.cpu.at.IsZero() {
		return ""
	}
	return strconv.FormatInt(s.Now().UnixNano()/int64(cpuSampleInterval), 10)
}

func (s *Scanner) FillCPU(view *View) {
	s.cpuMu.Lock()
	defer s.cpuMu.Unlock()
	defer func() { view.CPURefreshSeconds = s.cpu.refreshSeconds() }()
	if view.cpuRead < s.cpuApplied {
		if !s.cpu.at.IsZero() && maps.Equal(view.rootPIDs(), s.cpu.sampled) {
			s.cpu.fill(view)
		}
		return
	}
	s.cpuApplied = view.cpuRead
	if len(view.cpuRoots) == 0 {
		s.cpu = cpuUsageCache{}
		return
	}
	now := s.Now()
	if now.Before(s.cpu.retryAt) && maps.Equal(view.rootPIDs(), s.cpu.retryRoots) {
		return
	}
	for ref, pid := range s.cpu.sampled {
		if view.cpuRoots[ref].pid != pid {
			delete(s.cpu.sampled, ref)
			delete(s.cpu.ready, ref)
		}
	}
	if !view.hasCPUProcess() {
		s.cpu = view.cpuRetry(now)
		return
	}
	if bucket := now.Truncate(cpuSampleInterval); !bucket.Equal(s.cpu.at) {
		if bucket.Sub(s.cpu.at) > cpuPairMaxAge {
			s.cpu.last, s.cpu.sampled = ProcessUsageSample{}, nil
		}
		s.cpu.at = bucket
		sample, err := s.Processes.Usage(s.cpu.last)
		if err != nil {
			s.cpu = view.cpuRetry(now)
			return
		}
		s.cpu.usage = newCPUUsage(s.cpu.last, sample)
		s.cpu.last = sample
		previouslySampled := s.cpu.sampled
		s.cpu.ready, s.cpu.sampled = map[Ref]int{}, map[Ref]int{}
		confirmingBirth := false
		for ref, root := range view.cpuRoots {
			if root.observed(sample) {
				s.cpu.sampled[ref] = root.pid
				if previouslySampled[ref] == root.pid &&
					sameUsageProcess(s.cpu.usage.before.Processes[root.pid], sample.Processes[root.pid]) {
					s.cpu.ready[ref] = root.pid
				}
			} else if ref.Tool == ToolClaude && root.awaitingBirthProof(sample) {
				confirmingBirth = true
			}
		}
		if len(s.cpu.sampled) == 0 && !confirmingBirth {
			s.cpu = view.cpuRetry(now)
			return
		}
		s.cpu.retryAt = time.Time{}
	}
	s.cpu.fill(view)
}

func (cache cpuUsageCache) fill(view *View) {
	cores := cache.last.Cores
	if cores == 0 {
		cores = runtime.NumCPU()
	}
	view.fillCPU(cache.usage, cores, func(ref Ref, root cpuRoot) bool {
		return cache.sampled[ref] == root.pid && (cache.last.Instant || cache.ready[ref] == root.pid)
	})
}

func (v *View) cpuRetry(now time.Time) cpuUsageCache {
	return cpuUsageCache{retryAt: now.Add(cpuRetryInterval), retryRoots: v.rootPIDs()}
}

func (v *View) rootPIDs() map[Ref]int {
	pids := make(map[Ref]int, len(v.cpuRoots))
	for ref, root := range v.cpuRoots {
		pids[ref] = root.pid
	}
	return pids
}

func (v *View) hasCPUProcess() bool {
	for _, root := range v.cpuRoots {
		if root.pid > 0 {
			return true
		}
	}
	return false
}

// macOS ps rounds birth to a second. Claude rereads ownership on the next scan; Codex and Cursor cache it.
func (root cpuRoot) awaitingBirthProof(sample ProcessUsageSample) bool {
	reading := sample.Processes[root.pid]
	return sample.Instant && reading.BornAt.After(root.observedAt) &&
		reading.BornAt.Sub(root.observedAt) < time.Second && sample.TakenAt.Before(reading.BornAt.Add(cpuSampleInterval))
}

func (root cpuRoot) observed(sample ProcessUsageSample) bool {
	reading, ok := sample.Processes[root.pid]
	return ok && (!root.codex || reading.codex) && !reading.BornAt.IsZero() && !reading.BornAt.After(root.observedAt)
}

func (root cpuRoot) pids(sample ProcessUsageSample) []int {
	pids := []int{root.pid}
	for _, helper := range root.helpers {
		if helper.observed(sample) {
			pids = append(pids, helper.pid)
		}
	}
	return pids
}

func (v *View) ExcludeCPU(ref Ref) {
	delete(v.cpuRoots, ref)
}

func (v *View) fillCPU(usage cpuUsage, cores int, ready func(Ref, cpuRoot) bool) {
	roots := make([]int, 0, len(v.cpuRoots))
	sessions := make(map[int]int, len(v.cpuRoots))
	for ref, root := range v.cpuRoots {
		if !root.observed(usage.current) {
			continue
		}
		sessions[root.pid]++
		if ready(ref, root) {
			roots = append(roots, root.pids(usage.current)...)
		}
	}
	if total, known := usage.percent(roots); known {
		v.CPUCores = cores
		v.CPUTotalPercent = shownCPU(total, cores)
	}
	for i := range v.Conversations {
		row := &v.Conversations[i]
		ref := Ref{Tool: row.Tool, ID: row.ID}
		root := v.cpuRoots[ref]
		if !row.workingForCPU() || sessions[root.pid] != 1 || !root.observed(usage.current) || !ready(ref, root) {
			continue
		}
		if percent, known := usage.percent(root.pids(usage.current)); known {
			row.CPUPercent = shownCPU(percent, cores)
			// A tree that lost an orphan between counter readings can pull the summed total under one row.
			v.CPUTotalPercent = max(v.CPUTotalPercent, row.CPUPercent)
			if agent, known := usage.own(root.pid); known {
				row.CPUAgentPercent = min(shownCPU(agent, cores), row.CPUPercent)
			}
		}
	}
}

func shownCPU(percent float64, cores int) int {
	if percent < 1 {
		return 0
	}
	return min(int(math.Round(percent)), cores*100)
}

func (c Conversation) workingForCPU() bool {
	return c.Activity == ActivityWorking || (c.Activity == "" || c.Activity == ActivityIdle) && c.WorkingSubagents != nil && *c.WorkingSubagents > 0
}

func (c Conversation) workingLocalForCPU() bool {
	return !c.cpuOutsideScope && c.Live && c.workingForCPU() && c.State == StateWorking && c.App != AppCloud
}

func (c Conversation) workingPID() int {
	if !c.workingLocalForCPU() {
		return 0
	}
	if c.process != nil {
		return c.process.PID
	}
	return c.cpuPID
}

func (s *Scanner) attachPaneCPU(rows []Conversation, readTable func() ([]ProcessInfo, error)) {
	var readArgs sync.Once
	var paneArgs map[int]string
	args := func(pids []int) map[int]string {
		readArgs.Do(func() { paneArgs = s.Processes.Args(pids) })
		return paneArgs
	}
	for i := range rows {
		row := &rows[i]
		if !row.Live || !row.workingForCPU() || !slices.ContainsFunc(row.Helpers, func(h helper) bool {
			return h.Reach == reachPane
		}) {
			continue
		}
		table, err := readTable()
		if err != nil {
			return
		}
		row.Helpers = slices.Clone(row.Helpers)
		for i := range row.Helpers {
			helper := &row.Helpers[i]
			if helper.Reach != reachPane {
				continue
			}
			observedAt := s.Now()
			if pid, found := teammatePane(table, args, helper.member, row.ID); found {
				helper.cpuRoot = cpuRoot{pid: pid, observedAt: observedAt}
			}
		}
	}
}
