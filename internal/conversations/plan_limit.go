package conversations

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// PlanLimit is the share of a plan's usage limit Codex last recorded,
// in a listed session written today or in its latest rollouts of today
// or yesterday. It belongs to the account, which the record does not
// name, so it is one figure for the list.
type PlanLimit struct {
	Tool          Tool    `json:"tool"`
	UsedPercent   float64 `json:"usedPercent"`
	WindowMinutes int64   `json:"windowMinutes"`
	ResetsAt      string  `json:"resetsAt"`
	RecordedAt    string  `json:"recordedAt"`
}

// planReading is a Codex rate-limit record's primary window.
type planReading struct {
	at, resets time.Time
	used       float64
	window     int64
}

func (reading planReading) newerThan(other planReading) bool {
	return !reading.at.IsZero() && reading.at.After(other.at)
}

func (reading planReading) limit(now time.Time) *PlanLimit {
	if reading.at.IsZero() || !reading.resets.After(now) {
		return nil
	}
	return &PlanLimit{
		Tool: ToolCodex, UsedPercent: reading.used, WindowMinutes: reading.window,
		ResetsAt: reading.resets.UTC().Format(time.RFC3339), RecordedAt: reading.at.UTC().Format(time.RFC3339),
	}
}

type codexRateLimits struct {
	Primary *struct {
		UsedPercent   *float64 `json:"used_percent"`
		WindowMinutes int64    `json:"window_minutes"`
		ResetsAt      int64    `json:"resets_at"`
	} `json:"primary"`
}

// codexPlanReading is the primary window of a token_count event's
// rate_limits, when it holds a share from 0 to 100, a window and a reset.
func codexPlanReading(raw json.RawMessage, at time.Time) (planReading, bool) {
	var limits codexRateLimits
	if len(raw) == 0 || json.Unmarshal(raw, &limits) != nil || limits.Primary == nil {
		return planReading{}, false
	}
	primary := limits.Primary
	if primary.UsedPercent == nil || *primary.UsedPercent < 0 || *primary.UsedPercent > 100 ||
		primary.WindowMinutes <= 0 || primary.ResetsAt <= 0 {
		return planReading{}, false
	}
	return planReading{at: at, resets: time.Unix(primary.ResetsAt, 0), used: *primary.UsedPercent, window: primary.WindowMinutes}, true
}

const (
	// planTail is how much of a rollout's end is read for its plan
	// reading; Codex writes one on every token count.
	planTail = 512 << 10
	// planRollouts bounds how many of the latest rollouts are read for a
	// reading: a run that just started, or stopped before its first
	// token count, holds none.
	planRollouts = 5
)

type rolloutTail struct {
	path string
	size int64
	mod  time.Time
	plan planReading
}

// newestRolloutPlan is the newest reading at the end of the latest
// rollouts in Codex's session folders for today and yesterday, so a run
// the list leaves out, such as codex exec, still gives the account's
// share. A file's end is read again only when the file changed.
func (cache *tokenCache) newestRolloutPlan(codexDir string, now time.Time) planReading {
	if codexDir == "" {
		return planReading{}
	}
	var candidates []rolloutTail
	for _, day := range []time.Time{now, now.AddDate(0, 0, -1)} {
		dir := filepath.Join(codexDir, "sessions", day.Format("2006"), day.Format("01"), day.Format("02"))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasPrefix(name, "rollout-") || filepath.Ext(name) != ".jsonl" {
				continue
			}
			if info, err := entry.Info(); err == nil {
				candidates = append(candidates, rolloutTail{path: filepath.Join(dir, name), size: info.Size(), mod: info.ModTime()})
			}
		}
	}
	slices.SortFunc(candidates, func(a, b rolloutTail) int { return b.mod.Compare(a.mod) })
	kept := cache.rollouts
	cache.rollouts = make(map[string]rolloutTail)
	var newest planReading
	for _, candidate := range candidates[:min(len(candidates), planRollouts)] {
		if earlier, ok := kept[candidate.path]; ok && earlier.size == candidate.size && earlier.mod.Equal(candidate.mod) {
			candidate.plan = earlier.plan
		} else {
			candidate.plan = tailPlan(candidate.path, candidate.size)
		}
		cache.rollouts[candidate.path] = candidate
		if candidate.plan.newerThan(newest) {
			newest = candidate.plan
		}
	}
	return newest
}
func tailPlan(path string, size int64) planReading {
	f, err := os.Open(path)
	if err != nil {
		return planReading{}
	}
	defer func() { _ = f.Close() }()
	start := max(size-planTail, 0)
	data, err := io.ReadAll(io.NewSectionReader(f, start, size-start))
	if err != nil {
		return planReading{}
	}
	if start > 0 {
		// The first line is cut by the start of the read.
		if cut := bytes.IndexByte(data, '\n'); cut >= 0 {
			data = data[cut+1:]
		} else {
			return planReading{}
		}
	}
	var cursor tokenCursor
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, planTail+1)
	for lines.Scan() {
		cursor.codexLine(lines.Bytes(), time.Time{})
	}
	return cursor.plan
}
