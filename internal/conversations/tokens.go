package conversations

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TokenCounts are tokens a tool recorded, split by how they were used.
type TokenCounts struct {
	// Input is new input, not read from the cache.
	Input      int64 `json:"input"`
	CacheRead  int64 `json:"cacheRead"`
	CacheWrite int64 `json:"cacheWrite"`
	// Output includes thinking or reasoning.
	Output int64 `json:"output"`
}

func (c *TokenCounts) add(other TokenCounts) {
	c.Input += other.Input
	c.CacheRead += other.CacheRead
	c.CacheWrite += other.CacheWrite
	c.Output += other.Output
}

func (c TokenCounts) zero() bool { return c == TokenCounts{} }

// maxTokenLine bounds one line the token reader holds; a longer line is
// skipped. Transcript lines that carry usage are far shorter.
const maxTokenLine = 8 << 20

type tokenSource struct {
	codex bool
	path  string
	// written is when the row, or a Codex thread below it, was last
	// written; a row written before midnight used no tokens today.
	written time.Time
	// below are a Codex thread's subagent threads, each rollout once.
	below []tokenSource
}

func tokenSourceOf(c Conversation) (tokenSource, bool) {
	switch {
	case c.Tool == ToolClaude && c.file != "":
		return tokenSource{path: c.file, written: lastWritten(c)}, true
	case c.Tool == ToolCodex && c.rollout != "":
		source := tokenSource{codex: true, path: c.rollout, written: lastWritten(c)}
		named := map[string]bool{c.rollout: true}
		for _, thread := range c.threadsBelow {
			if named[thread.path] {
				continue
			}
			named[thread.path] = true
			source.below = append(source.below, thread)
			if thread.written.After(source.written) {
				source.written = thread.written
			}
		}
		return source, true
	}
	return tokenSource{}, false
}

// tokenCache keeps, per file, how far today's read reached, so a refresh
// reads only the lines written since.
type tokenCache struct {
	midnight time.Time
	files    map[string]*tokenCursor
	// listings keeps each session's subagent files by subagents folder, so
	// a refresh checks only the files written lately.
	listings map[string]*subagentListing
	// rollouts are the latest Codex rollouts of today or yesterday,
	// listed or not, by path, with the plan reading each one's end holds.
	rollouts map[string]rolloutTail
}

const (
	// subagentWalkEvery bounds how late a quiet subagent file written
	// again, or a new file in a nested folder, is counted.
	subagentWalkEvery = time.Minute
	// subagentHotSpan is how recently a file was written for a refresh
	// between full listings to check it.
	subagentHotSpan = 2 * time.Minute
	// subagentSettled is how long after the folder's last change a listing
	// must be taken to be kept: a file added in the same tick of a coarse
	// clock would not change the folder's time.
	subagentSettled = 2 * time.Second
)

// subagentListing is a subagents folder as its last full listing saw it:
// the folder's modification time and each .jsonl file's.
type subagentListing struct {
	walked, changed time.Time
	seen            map[string]time.Time
}

type tokenCursor struct {
	info   os.FileInfo
	offset int64
	// calls holds each Claude Code model call's usage by message id; a
	// call is written on one line per content block.
	calls map[string]TokenCounts
	sum   TokenCounts
	// base and last are a Codex thread's running totals: the last one
	// before midnight and the last one since.
	base, last TokenCounts
	plan       planReading
}

func (cursor *tokenCursor) today(codex bool) TokenCounts {
	if !codex {
		return cursor.sum
	}
	if cursor.last.zero() {
		return TokenCounts{}
	}
	return TokenCounts{
		Input:      max(cursor.last.Input-cursor.base.Input, 0),
		CacheRead:  max(cursor.last.CacheRead-cursor.base.CacheRead, 0),
		CacheWrite: max(cursor.last.CacheWrite-cursor.base.CacheWrite, 0),
		Output:     max(cursor.last.Output-cursor.base.Output, 0),
	}
}

// FillTokens sets the tokens each listed Claude Code and Codex session
// used since local midnight, and their total. It reads only what was
// written since its previous call, outside the scan lock.
func (s *Scanner) FillTokens(view *View) {
	s.tokensMu.Lock()
	defer s.tokensMu.Unlock()
	midnight := startOfDay(s.Now())
	if !s.tokens.midnight.Equal(midnight) || s.tokens.files == nil {
		s.tokens = tokenCache{midnight: midnight, files: map[string]*tokenCursor{}, listings: map[string]*subagentListing{}}
	}
	now := s.Now()
	read := make(map[string]bool)
	listed := make(map[string]bool)
	rows := make(map[Ref]TokenCounts)
	var total TokenCounts
	var plan planReading
	for ref, source := range view.tokenSources {
		if source.written.Before(midnight) {
			continue
		}
		var counts TokenCounts
		hot, quiet := s.tokens.sourceFiles(source, now, listed)
		// A file another row already read this fill, such as a Codex
		// subagent thread listed as its own row, keeps its count and
		// joins the total once.
		for i, path := range append(hot, quiet...) {
			var file TokenCounts
			if i < len(hot) && !read[path] {
				file = s.tokens.read(path, source.codex, midnight)
			} else {
				file = s.tokens.kept(path, source.codex, midnight)
			}
			if !read[path] {
				read[path] = true
				total.add(file)
				if cursor := s.tokens.files[path]; cursor != nil && cursor.plan.newerThan(plan) {
					plan = cursor.plan
				}
			}
			counts.add(file)
		}
		if !counts.zero() {
			rows[ref] = counts
		}
	}
	for path := range s.tokens.files {
		if !read[path] {
			delete(s.tokens.files, path)
		}
	}
	for dir := range s.tokens.listings {
		if !listed[dir] {
			delete(s.tokens.listings, dir)
		}
	}
	for i := range view.Conversations {
		row := &view.Conversations[i]
		if counts, ok := rows[Ref{Tool: row.Tool, ID: row.ID}]; ok {
			row.TokensToday = &counts
		}
	}
	if !total.zero() {
		view.TokensTodayTotal = &total
		view.TokensSince = midnight.Format(time.RFC3339)
	}
	if newest := s.tokens.newestRolloutPlan(s.Stores.CodexDir, now); newest.newerThan(plan) {
		plan = newest
	}
	view.PlanLimit = plan.limit(now)
}

func startOfDay(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
}

// sourceFiles are the source's transcript and the files its subagents
// wrote today. hot are to be read; quiet were not written lately and
// keep their counts unread.
func (cache *tokenCache) sourceFiles(source tokenSource, now time.Time, listed map[string]bool) (hot, quiet []string) {
	hot = []string{source.path}
	if source.codex {
		for _, thread := range source.below {
			if !thread.written.Before(cache.midnight) {
				hot = append(hot, thread.path)
			}
		}
		return hot, nil
	}
	dir := filepath.Join(strings.TrimSuffix(source.path, ".jsonl"), "subagents")
	info, err := os.Stat(dir)
	if err != nil {
		return hot, nil
	}
	listed[dir] = true
	listing := cache.listings[dir]
	if !listing.current(info.ModTime(), now) {
		listing = listSubagents(dir, info.ModTime(), now)
		cache.listings[dir] = listing
		for path, written := range listing.seen {
			if !written.Before(cache.midnight) {
				hot = append(hot, path)
			}
		}
		return hot, nil
	}
	for path, written := range listing.seen {
		switch {
		case written.Before(cache.midnight):
		case now.Sub(written) < subagentHotSpan:
			if info, err := os.Stat(path); err == nil {
				listing.seen[path] = info.ModTime()
			}
			hot = append(hot, path)
		default:
			quiet = append(quiet, path)
		}
	}
	return hot, quiet
}

func (listing *subagentListing) current(changed, now time.Time) bool {
	return listing != nil && listing.changed.Equal(changed) &&
		listing.walked.Sub(changed) > subagentSettled && now.Sub(listing.walked) < subagentWalkEvery
}

func listSubagents(dir string, changed, now time.Time) *subagentListing {
	listing := &subagentListing{walked: now, changed: changed, seen: map[string]time.Time{}}
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			listing.seen[path] = info.ModTime()
		}
		return nil
	})
	return listing
}

// kept is a quiet file's count from its last read, read again only when
// no read position is kept.
func (cache *tokenCache) kept(path string, codex bool, midnight time.Time) TokenCounts {
	if cursor := cache.files[path]; cursor != nil {
		return cursor.today(codex)
	}
	return cache.read(path, codex, midnight)
}

func (cache *tokenCache) read(path string, codex bool, midnight time.Time) TokenCounts {
	info, err := os.Stat(path)
	if err != nil {
		delete(cache.files, path)
		return TokenCounts{}
	}
	cursor := cache.files[path]
	if cursor == nil || !os.SameFile(cursor.info, info) || info.Size() < cursor.offset {
		cursor = &tokenCursor{}
		cache.files[path] = cursor
	}
	cursor.info = info
	if info.Size() > cursor.offset {
		cursor.readFrom(path, codex, midnight)
	}
	return cursor.today(codex)
}

var (
	usageField      = []byte(`"usage"`)
	tokenCountField = []byte(`"token_count"`)
)

// readFrom reads the complete lines past offset. A line longer than
// maxTokenLine is skipped, so a later call does not read it again.
func (cursor *tokenCursor) readFrom(path string, codex bool, midnight time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(cursor.offset, io.SeekStart); err != nil {
		return
	}
	reader := bufio.NewReaderSize(f, 64<<10)
	var long []byte
	var pending int64
	skipping := false
	for {
		chunk, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			pending += int64(len(chunk))
			if !skipping && len(long)+len(chunk) <= maxTokenLine {
				long = append(long, chunk...)
			} else {
				skipping, long = true, nil
			}
			continue
		}
		if err != nil {
			return
		}
		cursor.offset += pending + int64(len(chunk))
		if !skipping && len(long)+len(chunk) <= maxTokenLine {
			line := chunk
			if long != nil {
				long = append(long, chunk...)
				line = long
			}
			if codex {
				cursor.codexLine(line, midnight)
			} else {
				cursor.claudeLine(line, midnight)
			}
		}
		long, pending, skipping = nil, 0, false
	}
}

type claudeUsageLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	APIError  bool   `json:"isApiErrorMessage"`
	Message   *struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input      int64 `json:"input_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
			Output     int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func (cursor *tokenCursor) claudeLine(line []byte, midnight time.Time) {
	if !bytes.Contains(line, usageField) {
		return
	}
	var event claudeUsageLine
	if json.Unmarshal(line, &event) != nil || event.Type != "assistant" || event.APIError ||
		event.Message == nil || event.Message.Usage == nil || event.Message.Model == "<synthetic>" {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, event.Timestamp)
	if err != nil || at.Before(midnight) {
		return
	}
	usage := event.Message.Usage
	counts := TokenCounts{Input: usage.Input, CacheRead: usage.CacheRead, CacheWrite: usage.CacheWrite, Output: usage.Output}
	id := event.Message.ID
	if id == "" {
		cursor.sum.add(counts)
		return
	}
	earlier, seen := cursor.calls[id]
	if seen && counts.Output < earlier.Output {
		return
	}
	if cursor.calls == nil {
		cursor.calls = make(map[string]TokenCounts)
	}
	cursor.calls[id] = counts
	cursor.sum.add(TokenCounts{
		Input: counts.Input - earlier.Input, CacheRead: counts.CacheRead - earlier.CacheRead,
		CacheWrite: counts.CacheWrite - earlier.CacheWrite, Output: counts.Output - earlier.Output,
	})
}

type codexTokenLine struct {
	Timestamp string `json:"timestamp"`
	Payload   struct {
		Type string `json:"type"`
		// RateLimits is decoded on its own, so a field of an unexpected
		// type there does not lose the line's token total.
		RateLimits json.RawMessage `json:"rate_limits"`
		Info       *struct {
			Total *struct {
				Input  int64 `json:"input_tokens"`
				Cached int64 `json:"cached_input_tokens"`
				Output int64 `json:"output_tokens"`
			} `json:"total_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

// codexLine keeps a thread's running total, Codex writing the whole
// thread's usage on each event, its input including cached input, and its
// latest plan-limit reading.
func (cursor *tokenCursor) codexLine(line []byte, midnight time.Time) {
	if !bytes.Contains(line, tokenCountField) {
		return
	}
	var event codexTokenLine
	if json.Unmarshal(line, &event) != nil || event.Payload.Type != "token_count" {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, event.Timestamp)
	if err != nil {
		return
	}
	if reading, ok := codexPlanReading(event.Payload.RateLimits, at); ok && !at.Before(cursor.plan.at) {
		cursor.plan = reading
	}
	if event.Payload.Info == nil || event.Payload.Info.Total == nil {
		return
	}
	total := event.Payload.Info.Total
	counts := TokenCounts{Input: max(total.Input-total.Cached, 0), CacheRead: total.Cached, Output: total.Output}
	if at.Before(midnight) {
		cursor.base = counts
	} else {
		cursor.last = counts
	}
}
