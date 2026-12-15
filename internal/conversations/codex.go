package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// Codex indexes its threads in state_<n>.sqlite and keeps each prompt in
// thread_history_<n>.sqlite, so neither the compressed rollout files nor
// a zstd library are needed to list them. Only a thread a process has
// loaded has its rollout read, for whether a turn runs; Codex writes
// that one as plain lines.

var codexStatePattern = regexp.MustCompile(`^state_([0-9]+)\.sqlite$`)
var codexHistoryPattern = regexp.MustCompile(`^thread_history_([0-9]+)\.sqlite$`)

// codexThread is a row of the threads table. Review and subagent
// threads have another thread_source and are left out.
type codexThread struct {
	ID               string `json:"id"`
	Cwd              string `json:"cwd"`
	CreatedAtMs      int64  `json:"created_at_ms"`
	UpdatedAtMs      int64  `json:"updated_at_ms"`
	Originator       string `json:"originator"`
	Source           string `json:"source"`
	GitBranch        string `json:"git_branch"`
	Name             string `json:"name"`
	Title            string `json:"title"`
	FirstUserMessage string `json:"first_user_message"`
	// RolloutPath is the file Codex appends the thread's events to.
	RolloutPath string `json:"rollout_path"`
	// Archived is 1 for a thread archived in Codex, and ArchivedAt is
	// when, in seconds since 1970, or 0 when Codex kept no time.
	Archived   int   `json:"archived"`
	ArchivedAt int64 `json:"archived_at"`
	// Model and ReasoningEffort can lag the rollout, so they count only
	// when its tail holds no turn context.
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
}

const codexThreadsQuery = `SELECT id, cwd, created_at_ms, updated_at_ms, coalesce(originator, '') AS originator,
  coalesce(source, '') AS source, coalesce(git_branch, '') AS git_branch, coalesce(name, '') AS name,
  coalesce(title, '') AS title, coalesce(first_user_message, '') AS first_user_message,
  coalesce(rollout_path, '') AS rollout_path, archived, coalesce(archived_at, 0) AS archived_at,
  coalesce(model, '') AS model, coalesce(reasoning_effort, '') AS reasoning_effort
FROM threads
WHERE thread_source = 'user'
ORDER BY updated_at_ms DESC`

type codexLastPrompt struct {
	ThreadID string          `json:"thread_id"`
	Content  json.RawMessage `json:"content"`
}

// The newest user message of each thread, through the index on user messages.
const codexLastPromptsQuery = `SELECT t.thread_id AS thread_id, json_extract(t.item_json, '$.content') AS content
FROM thread_items t
JOIN (SELECT thread_id, max(rollout_ordinal) AS ordinal FROM thread_items WHERE item_type = 'userMessage' GROUP BY thread_id) newest
  ON t.thread_id = newest.thread_id AND t.rollout_ordinal = newest.ordinal`

type codexLastReply struct {
	ThreadID string `json:"thread_id"`
	replyEnds
	Asked string `json:"asked"`
}

// codexLastRepliesQuery reads, for each listed thread, the last agent
// message after its last prompt, through the index on prompts and the
// one on items by ordinal. A prompt typed while a turn runs is stored in
// that turn, so turns do not mark what came after it. Each row holds
// at most the first and last replyCheckedBytes+1 characters of the
// message, so a long reply costs a fixed amount.
func codexLastRepliesQuery(threads []string) string {
	return `SELECT a.thread_id AS thread_id,
  ` + replyEndsColumns(`coalesce(json_extract(a.item_json, '$.text'), '')`) + `,
  substr(coalesce(json_extract(a.item_json, '$.questions[0].title'), ''), 1, ` + strconv.Itoa(replyCheckedBytes+1) + `) AS asked
FROM (SELECT p.thread_id AS thread_id,
        (SELECT max(i.rollout_ordinal) FROM thread_items i
         WHERE i.thread_id = p.thread_id AND i.rollout_ordinal > p.ordinal AND i.item_type = 'agentMessage') AS ordinal
      FROM (SELECT thread_id, max(rollout_ordinal) AS ordinal FROM thread_items
            WHERE item_type = 'userMessage' AND thread_id IN ('` + strings.Join(threads, "', '") + `')
            GROUP BY thread_id) p) latest
JOIN thread_items a ON a.thread_id = latest.thread_id AND a.rollout_ordinal = latest.ordinal`
}

func (s *Scanner) scanCodex(ctx context.Context, opts ScanOptions) sourceResult {
	statePath := newestNumbered(s.Stores.CodexDir, codexStatePattern)
	if statePath == "" {
		return missing(ToolCodex, "No Codex thread index in "+s.Stores.CodexDir)
	}
	threads, err := queryRows[codexThread](ctx, s.SQLite, statePath, codexThreadsQuery)
	if errors.Is(err, errNoSQLite) {
		return needsSQLite(ToolCodex, "Reading Codex threads needs the sqlite3 command")
	}
	if err != nil {
		return missing(ToolCodex, "Could not read Codex's thread index "+filepath.Base(statePath))
	}
	lastPrompts := s.codexLastPrompts(ctx)
	editor := extensionEditor(s.Stores.Home, "openai.chatgpt", opts.Editor)
	conversations := make([]Conversation, 0, len(threads))
	rollouts := map[string]string{}
	textsOf := map[string]texts{}
	var execThreads []codexThread
	held := make(map[string]string, len(threads))
	rolloutsSeen := make(map[string]bool, len(threads))
	for _, thread := range threads {
		if !sessionIDPattern.MatchString(thread.ID) {
			continue
		}
		held[thread.ID] = ""
		if thread.RolloutPath != "" {
			held[thread.ID] = inStore(s.Stores.CodexDir, thread.RolloutPath)
		}
		if codexExec(thread) {
			execThreads = append(execThreads, thread)
			continue
		}
		c := Conversation{
			Tool: ToolCodex, ID: thread.ID, Folder: thread.Cwd, Branch: thread.GitBranch,
			StartedAt: timeFromMillis(thread.CreatedAtMs), UpdatedAt: timeFromMillis(thread.UpdatedAtMs),
			appArchived: thread.Archived == 1,
		}
		if thread.ArchivedAt > 0 {
			c.appArchivedAt = time.Unix(thread.ArchivedAt, 0)
		}
		textsOf[thread.ID] = texts{title: firstNonEmpty(thread.Name, thread.Title), firstPrompt: thread.FirstUserMessage, lastPrompt: lastPrompts[thread.ID]}
		if rollout, ok := s.codexRollout(thread.RolloutPath); ok {
			c.rollout = rollout
			rolloutsSeen[rollout] = true
		}
		c.indexRan = runsOn{model: thread.Model, effort: thread.ReasoningEffort}
		codexRoute(&c, thread, editor)
		conversations = append(conversations, c)
		rollouts[thread.ID] = thread.RolloutPath
	}
	holdersReadAt := s.Now()
	runPIDs, holdersErr := s.markLiveCodexThreads(conversations, rollouts, execThreads)
	// Runs whose locks cannot be read may work or not; none is listed.
	var runs []codexExecRun
	var runRows []Conversation
	var linkErr error
	if holdersErr == nil {
		runs, runRows, linkErr = s.codexRuns(execThreads, runPIDs, holdersReadAt, editor)
	}
	workerRollouts, workerRows := s.codexWorkingSubagents(ctx, statePath, conversations, editor)
	s.rolloutsMu.Lock()
	s.codexLiveRollouts = append(s.codexLiveRollouts, workerRollouts...)
	s.rolloutsMu.Unlock()
	conversations = withinCodex(conversations, opts.Within)
	ids := make([]string, 0, len(conversations))
	for _, c := range conversations {
		ids = append(ids, c.ID)
	}
	lastReplies, err := s.codexLastReplies(ctx, ids)
	for i := range conversations {
		t, said := textsOf[conversations[i].ID], lastReplies[conversations[i].ID]
		t.reply, t.question = said.reply, said.question
		// A prompt with no text, such as an image, still gets a reply, so only a thread with neither is empty.
		// Replies that could not be read leave it unknown, and unknown is kept.
		conversations[i].untyped = err == nil && t == texts{}
		s.fill(&conversations[i], t)
	}
	result := found(ToolCodex, conversations)
	result.runs = runs
	result.unlisted = append(slices.Clip(runRows), workerRows...)
	var notes []string
	if err != nil {
		notes = append(notes, "Could not read Codex's latest replies from "+filepath.Base(newestNumbered(s.Stores.CodexDir, codexHistoryPattern)))
	}
	if unread, ok := errors.AsType[*environmentError](linkErr); ok {
		notes = append(notes, "Codex runs started from Claude Code could not be linked to their session: "+string(unread.reason))
	}
	result.source.Note = strings.Join(notes, ". ")
	if ctx.Err() == nil {
		result.inventories = provenBy(sourceCodex, ToolCodex, s.Stores.CodexDir, held)
		forget(s.codexRan, rolloutsSeen)
	}
	return result
}

func withinCodex(rows []Conversation, roots []string) []Conversation {
	if len(roots) == 0 {
		return rows
	}
	outside := map[int]bool{}
	for _, c := range rows {
		if c.cpuPID > 0 && c.Live && c.workingForCPU() && !inAnyRoot(c.Folder, roots) {
			outside[c.cpuPID] = true
			for _, helper := range c.Helpers {
				if helper.cpuRoot.pid > 0 {
					outside[helper.cpuRoot.pid] = true
				}
			}
		}
	}
	kept := within(rows, roots)
	for i := range kept {
		c := &kept[i]
		c.cpuOutsideScope = outside[c.cpuPID] || slices.ContainsFunc(c.Helpers, func(h helper) bool { return outside[h.cpuRoot.pid] })
	}
	return kept
}

// codexRoute opens a thread where it started: the editor extension, a
// desktop app, or a terminal.
func codexRoute(c *Conversation, thread codexThread, editor editorApp) {
	switch {
	case thread.Originator == "Codex Desktop":
		c.App = AppDesktop
		c.Open = Route{Kind: RouteLink, Label: "Open in Codex app", Link: "codex://threads/" + c.ID}
	case thread.Originator == "T3 Code":
		c.App = AppDesktop
		c.Open = t3Route
		c.t3 = &t3Thread{}
	case thread.Originator == "codex_vscode" || (thread.Originator == "" && thread.Source == "vscode"):
		c.App = AppIDE
		c.editor = &editor
		c.Open = Route{Kind: RouteLink, Label: "Open in " + editor.label, Link: editor.id + "://openai.chatgpt/local/" + c.ID}
	default:
		c.App = AppCLI
		c.Open = Route{Kind: RouteTerminal, Label: "Resume in Terminal", Command: resumeIn(c.Folder, "codex resume "+c.ID)}
	}
}

// codexExec is a `codex exec` run: a job a program started, not a
// conversation a person resumes.
func codexExec(thread codexThread) bool {
	return thread.Originator == "codex_exec" || thread.Source == "exec"
}

// liveWindow bounds the stores searched when identifying the current terminal session.
const liveWindow = 7 * 24 * time.Hour

// markLiveCodexThreads marks the threads a running Codex process has
// loaded. Codex keeps thread-writer-locks/<id>.lock open while a process
// holds the thread; the files stay after it exits, so the test is
// whether a process still has one open. An open CLI thread switches to
// the terminal that runs it, since a second resume would compete with it.
// A loaded thread whose rollout says a turn runs is working. The same
// read asks which `codex exec` runs a process still holds, and returns
// the pid that holds each, or the error when the holders could not be read.
func (s *Scanner) markLiveCodexThreads(conversations []Conversation, rollouts map[string]string, execThreads []codexThread) (map[string]int, error) {
	var liveRollouts []string
	locksDir := filepath.Join(s.Stores.CodexDir, "thread-writer-locks")
	lockOf := map[string]int{}
	for i, c := range conversations {
		lockOf[filepath.Join(locksDir, c.ID+".lock")] = i
	}
	runOf := map[string]codexThread{}
	for _, thread := range execThreads {
		runOf[filepath.Join(locksDir, thread.ID+".lock")] = thread
	}
	runPIDs := map[string]int{}
	// One read of the folder, however many threads it keeps: a held lock
	// of any age keeps its thread live. See BenchmarkHolders.
	held := map[string]int{}
	_, err := os.Stat(locksDir)
	if err == nil {
		held, err = s.Processes.HoldersUnder(locksDir)
	}
	// A Codex that keeps no lock folder leaves no mark of a loaded thread.
	if err == nil {
		// Only a terminal or T3 Code thread is known to hold its lock while it runs.
		var locks []string
		for lock, i := range lockOf {
			if processShowsLive(conversations[i]) {
				locks = append(locks, lock)
			}
		}
		unseen := outOfSight(locksDir, locks, held)
		for lock, i := range lockOf {
			conversations[i].liveRead = processShowsLive(conversations[i]) && !unseen[lock]
			conversations[i].liveUnknown = processShowsLive(conversations[i]) && unseen[lock]
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		for _, i := range lockOf {
			conversations[i].liveUnknown = processShowsLive(conversations[i])
		}
	}
	for lock, pid := range held {
		if run, isRun := runOf[lock]; isRun {
			if pid > 0 {
				runPIDs[run.ID] = pid
			}
			// A run that ends writes its last turn to its rollout.
			if rollout, ok := s.codexRollout(run.RolloutPath); ok {
				liveRollouts = append(liveRollouts, rollout)
			}
			continue
		}
		i, ok := lockOf[lock]
		if !ok {
			continue
		}
		c := &conversations[i]
		c.Live = true
		c.cpuPID = pid
		if rollout, ok := s.codexRollout(rollouts[c.ID]); ok {
			liveRollouts = append(liveRollouts, rollout)
			var quiet time.Time
			stamp := fileStamp(rollout)
			turn := codexTurnOf(rollout)
			ran := s.keepCodexRan(rollout, stamp, turn.ran, c.indexRan)
			c.Model, c.Effort = ran.model, ran.effort
			c.Activity, quiet, c.WorkingSince = codexActivity(rollout, turn, s.Now())
			if !quiet.IsZero() {
				c.QuietSince = quiet.UTC().Format(time.RFC3339)
			}
		}
		focusLive(c, pid)
	}
	// A turn that begins or ends writes only to the rollout, so the
	// rollouts of loaded threads are among the files a Codex read depends on.
	s.rolloutsMu.Lock()
	s.codexLiveRollouts = liveRollouts
	s.rolloutsMu.Unlock()
	return runPIDs, err
}

// codexRuns turns the `codex exec` threads a process holds into runs
// listed under the Claude Code session in that process's environment,
// and into the rows that open them: the process that runs one is
// focused, never resumed a second time. A run whose process names no
// session, or one no process holds, which has finished, is not listed.
// When the environments cannot be read, no run is linked.
func (s *Scanner) codexRuns(execThreads []codexThread, runPIDs map[string]int, holdersReadAt time.Time, editor editorApp) ([]codexExecRun, []Conversation, error) {
	if len(runPIDs) == 0 {
		return nil, nil, nil
	}
	pids := slices.Sorted(maps.Values(runPIDs))
	parents, err := s.Processes.ClaudeParents(slices.Compact(pids))
	if err != nil {
		return nil, nil, err
	}
	var runs []codexExecRun
	var rows []Conversation
	for _, thread := range execThreads {
		pid, running := runPIDs[thread.ID]
		if !running {
			continue
		}
		parent, linked := parents[pid]
		if !linked {
			continue
		}
		run := codexExecRun{
			helper: helper{
				Tool: ToolCodex, ID: thread.ID, State: helperWorking,
				Title:     s.helperTitle(firstNonEmpty(thread.Name, thread.Title), thread.FirstUserMessage),
				UpdatedAt: timeFromMillis(thread.UpdatedAtMs),
				cpuRoot:   cpuRoot{pid: pid, observedAt: holdersReadAt},
			},
			startedBy: Ref{Tool: ToolClaude, ID: parent},
		}
		runs = append(runs, run)
		row := Conversation{Tool: ToolCodex, ID: thread.ID, Folder: thread.Cwd, Title: run.helper.Title, UpdatedAt: run.helper.UpdatedAt}
		codexRoute(&row, thread, editor)
		focusLive(&row, pid)
		rows = append(rows, row)
	}
	return runs, rows, nil
}

// focusLive makes a terminal thread that process pid holds open by
// switching to that process, since a second resume would compete with it.
func focusLive(c *Conversation, pid int) {
	if c.App != AppCLI {
		return
	}
	c.process = &liveProcess{PID: pid}
	c.Open = Route{Kind: RouteFocus, Label: "Open in Terminal", Command: c.Open.Command}
}

// codexRollout checks a rollout path from the thread index before it
// is opened: a plain-lines file under Codex's own folder.
func (s *Scanner) codexRollout(path string) (string, bool) {
	if path == "" || filepath.Ext(path) != ".jsonl" {
		return "", false
	}
	inside, ok := filealias.PathBelow(s.Stores.CodexDir, path)
	if !ok || filepath.IsAbs(inside) {
		return "", false
	}
	return path, true
}

// codexQuietSpan is how long a turn may write nothing before it is
// taken to wait for the person. Codex does not write down that it asks
// for an approval or for input, and a turn that hangs or lost its end
// never says so either. All three look the same: a turn that began and
// a rollout that holds still. A turn that works writes as it goes, so
// one silent for this long needs a look, at the price of a command that
// runs longer reading as a wait.
const codexQuietSpan = 5 * time.Minute

// codexActivity is what a loaded thread does, read from its rollout:
// working while a turn runs and writes, waiting once that turn has
// written nothing for codexQuietSpan, and nothing the rollout can say
// between turns. A wait comes with the rollout's last write, since the
// wait is only read from that silence.
func codexActivity(rollout string, turn codexTurn, now time.Time) (Activity, time.Time, string) {
	if !turn.running {
		return "", time.Time{}, ""
	}
	info, err := os.Stat(rollout)
	if err != nil {
		return "", time.Time{}, ""
	}
	if now.Sub(info.ModTime()) >= codexQuietSpan {
		return ActivityWaiting, info.ModTime(), ""
	}
	return ActivityWorking, time.Time{}, formatWorkingSince(turn.started, now)
}

// codexRolloutTail is how much of a rollout's end is read for its last
// turn event. Events between two of them run to megabytes in a long
// turn; see codexTurnOf for a tail that holds none.
const codexRolloutTail = 256 << 10

// codexTurnEvents are the events that begin and end a turn, and
// whether a turn runs after each.
var codexTurnEvents = map[string]bool{
	"task_started":  true,
	"task_complete": false,
	"turn_aborted":  false,
}

type codexTurn struct {
	running bool
	known   bool
	started time.Time
	// ran is the newest turn context in the same tail; empty when the
	// tail holds none.
	ran runsOn
}

func readCodexTurnEvent(turn *codexTurn, line []byte) error {
	var event struct {
		Type      string          `json:"type"`
		Timestamp json.RawMessage `json:"timestamp"`
		Payload   struct {
			Type string `json:"type"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return err
	}
	if running, known := codexTurnEvents[event.Payload.Type]; event.Type == "event_msg" && known {
		*turn = codexTurn{running: running, known: true}
		if running {
			var timestamp string
			if json.Unmarshal(event.Timestamp, &timestamp) == nil {
				turn.started, _ = time.Parse(time.RFC3339Nano, timestamp)
			}
		}
	}
	return nil
}

// codexTurnOf reads the last turn event and the newest turn context. A
// cut tail with no event is assumed to be mid-turn, with no known start
// time.
func codexTurnOf(path string) codexTurn {
	file, err := os.Open(path)
	if err != nil {
		return codexTurn{}
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return codexTurn{}
	}
	from := max(info.Size()-codexRolloutTail, 0)
	tail := make([]byte, info.Size()-from)
	if _, err := file.ReadAt(tail, from); err != nil && !errors.Is(err, io.EOF) {
		return codexTurn{}
	}
	lines := strings.Split(string(tail), "\n")
	if from > 0 {
		lines = lines[1:]
	}
	var turn codexTurn
	var ran runsOn
	for _, line := range slices.Backward(lines) {
		if !turn.known && readCodexTurnEvent(&turn, []byte(line)) != nil {
			continue
		}
		if ran == (runsOn{}) {
			ran = codexTurnContext(line)
		}
		if turn.known && ran != (runsOn{}) {
			break
		}
	}
	if !turn.known {
		turn = codexTurn{running: from > 0}
	}
	turn.ran = ran
	return turn
}

// codexTurnContext is the model and effort a turn_context line names.
func codexTurnContext(line string) runsOn {
	if !strings.Contains(line, `"turn_context"`) {
		return runsOn{}
	}
	var event struct {
		Type    string `json:"type"`
		Payload struct {
			Model  string `json:"model"`
			Effort string `json:"effort"`
		} `json:"payload"`
	}
	if json.Unmarshal([]byte(line), &event) != nil || event.Type != "turn_context" {
		return runsOn{}
	}
	return runsOn{model: event.Payload.Model, effort: event.Payload.Effort}
}

// codexLastPrompts maps thread ids to their newest prompt. Threads the
// history store does not cover show no latest prompt.
func (s *Scanner) codexLastPrompts(ctx context.Context) map[string]string {
	prompts := map[string]string{}
	historyPath := newestNumbered(s.Stores.CodexDir, codexHistoryPattern)
	if historyPath == "" {
		return prompts
	}
	rows, err := queryRows[codexLastPrompt](ctx, s.SQLite, historyPath, codexLastPromptsQuery)
	if err != nil {
		return prompts
	}
	for _, row := range rows {
		prompts[row.ThreadID] = codexContentText(row.Content)
	}
	return prompts
}

// codexReplyBatch bounds how many thread ids one reply query names, so
// the query stays far below the size of one command-line argument.
const codexReplyBatch = 500

// codexLastReplies maps thread ids to their agent's latest message. It
// is a query of its own, so a history store it cannot read still shows
// the prompts. threads are ids that passed sessionIDPattern, so they
// are safe inside the query.
func (s *Scanner) codexLastReplies(ctx context.Context, threads []string) (map[string]texts, error) {
	replies := map[string]texts{}
	historyPath := newestNumbered(s.Stores.CodexDir, codexHistoryPattern)
	if historyPath == "" {
		return replies, nil
	}
	for batch := range slices.Chunk(threads, codexReplyBatch) {
		rows, err := queryRows[codexLastReply](ctx, s.SQLite, historyPath, codexLastRepliesQuery(batch))
		if err != nil {
			return replies, fmt.Errorf("read Codex's latest replies from %s: %w", filepath.Base(historyPath), err)
		}
		for _, row := range rows {
			if reply, question := row.said(row.Asked); reply != "" || question != "" {
				replies[row.ThreadID] = texts{reply: reply, question: question}
			}
		}
	}
	return replies, nil
}

// codexContentText joins the text parts of a user message. sqlite3
// returns the json_extract result as a JSON string holding the array.
func codexContentText(raw json.RawMessage) string {
	var encoded string
	if json.Unmarshal(raw, &encoded) == nil {
		raw = json.RawMessage(encoded)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, part := range parts {
		if part.Type == "text" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// newestNumbered returns the file in dir matching pattern with the
// highest number, as Codex bumps the number on a schema change.
func newestNumbered(dir string, pattern *regexp.Regexp) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	type numbered struct {
		n    int
		name string
	}
	var candidates []numbered
	for _, entry := range entries {
		match := pattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		n, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		candidates = append(candidates, numbered{n, entry.Name()})
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].n > candidates[j].n })
	return filepath.Join(dir, candidates[0].name)
}

// codexRanOnPage sets the model and effort of the page's Codex rows from
// the end of each rollout, read once while the rollout and the thread
// index stay the same. A live row was read with its turn.
func (s *Scanner) codexRanOnPage(page []Conversation) {
	for i := range page {
		c := &page[i]
		if c.Tool != ToolCodex || c.Live {
			continue
		}
		ran := c.indexRan
		stamp := fileStamp(c.rollout)
		entry, known := s.codexRan[c.rollout]
		switch {
		case c.rollout == "" || stamp == fileStamp(""):
			delete(s.codexRan, c.rollout)
		case known && entry.stamp == stamp && entry.value.index == c.indexRan:
			ran = entry.value.ran
		default:
			ran = s.keepCodexRan(c.rollout, stamp, codexTurnOf(c.rollout).ran, c.indexRan)
		}
		c.Model, c.Effort = ran.model, ran.effort
	}
}

// codexRanEntry is what a rollout runs on, and the thread index's value
// when that was read.
type codexRanEntry struct {
	ran, index runsOn
}

// keepCodexRan records what a rollout read at stamp runs on. Many tails
// hold no turn context: those keep the value read before while the thread
// index names the same one, or else take the index's.
func (s *Scanner) keepCodexRan(rollout, stamp string, tail, index runsOn) runsOn {
	ran := tail
	if before := s.codexRan[rollout].value; ran == (runsOn{}) && before.index == index {
		ran = before.ran
	}
	if ran == (runsOn{}) {
		ran = index
	}
	if s.codexRan == nil {
		s.codexRan = map[string]cached[codexRanEntry]{}
	}
	s.codexRan[rollout] = cached[codexRanEntry]{stamp: stamp, value: codexRanEntry{ran: ran, index: index}}
	return ran
}
