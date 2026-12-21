package conversations

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Native task events are read only for live parents or children. Keep a cursor
// so a long-running session does not reread its history every five seconds.
type nativeLog[T any] struct {
	info   os.FileInfo
	offset int64
	value  T
}

func readNativeLog[T any](path string, kept *nativeLog[T], fresh func() T, visit func(*T, []byte) error) (*nativeLog[T], error) {
	file, err := os.Open(path)
	if err != nil {
		return kept, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return kept, err
	}
	if kept == nil || !os.SameFile(kept.info, info) || info.Size() < kept.offset || (info.Size() == kept.offset && !info.ModTime().Equal(kept.info.ModTime())) {
		kept = &nativeLog[T]{info: info, value: fresh()}
	}
	reader := bufio.NewScanner(io.NewSectionReader(file, kept.offset, info.Size()-kept.offset))
	reader.Buffer(make([]byte, 64<<10), 8<<20)
	reader.Split(func(data []byte, _ bool) (int, []byte, error) {
		if at := bytes.IndexByte(data, '\n'); at >= 0 {
			return at + 1, data[:at+1], nil
		}
		return 0, nil, nil // A partial final line waits for its next write.
	})
	for reader.Scan() {
		line := reader.Bytes()
		if err := visit(&kept.value, line); err != nil {
			return nil, err
		}
		kept.offset += int64(len(line))
	}
	if err := reader.Err(); err != nil {
		return nil, err
	}
	kept.info = info
	return kept, nil
}

type claudeWorkerEvents struct {
	tasks            map[string]nativeTaskEvent
	pending          map[string]bool
	calls            map[string]string
	shellCalls       map[string]claudeShellCall
	backgroundShells []claudeShellCall
	mainWorking      bool
	// teammates are the agent team members this transcript spawned.
	teammates map[string]claudeTeammate
	// own is whether this transcript's own agent takes a turn, sidechain
	// lines included, as a teammate's transcript says it; ownKnown is
	// false before any line says so.
	own      nativeTaskEvent
	ownKnown bool
	// background is the work this transcript's agent started that outlives
	// its turn, by task id: true for a background subagent, false for a
	// background shell. An entry stays after the work ends; the task
	// events say whether it did.
	background map[string]bool
}

type nativeTaskEvent struct {
	working bool
	resumed bool
	// completed: the agent's stop was notified as `completed`. Claude Code
	// says so both for an agent that finished and for one that waits on
	// background work of its own.
	completed bool
	// saidWaiting: that notification's note says the agent waits on
	// background work of its own.
	saidWaiting bool
	// waiting: the agent ended its turn and waits on background work it
	// started. Set when a session's events are put together, never by a
	// single line.
	waiting bool
	at      time.Time
}

func (events *claudeWorkerEvents) startBackground(id string, agent bool) {
	if events.background == nil {
		events.background = map[string]bool{}
	}
	events.background[id] = agent
}

// Statuses of a task notification that say the task no longer runs.
var taskEndStatuses = []string{"completed", "failed", "killed", "stopped"}

// How the note of a `completed` notification starts when the agent waits
// on background work of its own. Nothing structured says so.
const waitingNotePrefix = "This agent stopped with background work of its own still running"

func newClaudeWorkerEvents() claudeWorkerEvents {
	return claudeWorkerEvents{tasks: map[string]nativeTaskEvent{}, pending: map[string]bool{}, calls: map[string]string{}, teammates: map[string]claudeTeammate{}}
}

// Claude Code records Agent/Task dispatches, async launches, task notifications,
// successful stops and resumed agents in its own transcript. No prompt text or
// worker output is returned to the client.
func (events *claudeWorkerEvents) visit(line []byte, startedAt int64) error {
	var event struct {
		Type        string `json:"type"`
		Timestamp   string `json:"timestamp"`
		IsSidechain bool   `json:"isSidechain"`
		IsMeta      bool   `json:"isMeta"`
		Origin      *struct {
			Kind string `json:"kind"`
		} `json:"origin"`
		Operation string `json:"operation"`
		Content   string `json:"content"`
		Message   struct {
			Content    json.RawMessage `json:"content"`
			StopReason string          `json:"stop_reason"`
		} `json:"message"`
		Result json.RawMessage `json:"toolUseResult"`
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return err
	}
	if event.Type != "assistant" && event.Type != "user" && event.Type != "queue-operation" {
		return nil
	}
	when, err := time.Parse(time.RFC3339Nano, event.Timestamp)
	if err != nil || when.UnixMilli() < startedAt {
		return nil
	}
	switch {
	case event.Type == "assistant" && slices.Contains(turnEnds, event.Message.StopReason):
		events.own, events.ownKnown = nativeTaskEvent{at: when}, true
	case event.Type == "assistant" && slices.Contains(turnSteps, event.Message.StopReason),
		event.Type == "user" && !event.IsMeta:
		events.own, events.ownKnown = nativeTaskEvent{working: true, at: when}, true
	}
	if !event.IsSidechain {
		switch event.Type {
		case "assistant":
			switch {
			case slices.Contains(turnEnds, event.Message.StopReason):
				events.mainWorking = false
			case slices.Contains(turnSteps, event.Message.StopReason):
				events.mainWorking = true
			}
		case "user":
			if !event.IsMeta && (event.Origin == nil || event.Origin.Kind == "human") {
				if content := event.Message.Content; !bytes.HasPrefix(content, []byte("[")) || !bytes.Contains(content, []byte(`"tool_result"`)) {
					if prompt, typed := claudeContentText(content); typed && typedText(prompt) != "" {
						events.mainWorking = true
					}
				}
			}
		}
	}
	if event.Type == "queue-operation" && event.Operation == "enqueue" && strings.HasPrefix(event.Content, "<task-notification>") {
		id := notificationField(event.Content, "task-id")
		if status := notificationField(event.Content, "status"); slices.Contains(taskEndStatuses, status) {
			completed := status == "completed"
			events.tasks[id] = nativeTaskEvent{
				completed:   completed,
				saidWaiting: completed && strings.HasPrefix(notificationField(event.Content, "note"), waitingNotePrefix),
				at:          when,
			}
			delete(events.pending, notificationField(event.Content, "tool-use-id"))
		}
	}
	// Claude Code hands a task notification to the agent that started the
	// task as a line of its own, which starts that agent's next turn. Only
	// the origin marks it: a prompt can quote the same tags.
	if event.Type == "user" && event.Origin != nil && event.Origin.Kind == "task-notification" {
		events.own, events.ownKnown = nativeTaskEvent{working: true, at: when}, true
		if text, typed := claudeContentText(event.Message.Content); typed {
			id := notificationField(text, "task-id")
			if agent, started := events.background[id]; started && !agent && slices.Contains(taskEndStatuses, notificationField(text, "status")) {
				events.tasks[id] = nativeTaskEvent{at: when}
			}
		}
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Name      string          `json:"name"`
		ID        string          `json:"id"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
		Input     json.RawMessage `json:"input"`
	}
	if len(event.Message.Content) == 0 || event.Message.Content[0] != '[' {
		return nil
	}
	if err := json.Unmarshal(event.Message.Content, &blocks); err != nil {
		return err
	}
	for _, block := range blocks {
		if event.Type == "assistant" && block.Type == "tool_use" {
			switch block.Name {
			case "Bash":
				events.recordShellCall(block.ID, block.Input, when)
			case "Agent", "Task":
				events.pending[block.ID] = true
				events.calls[block.ID] = block.Name
			case "TaskStop", "SendMessage":
				events.calls[block.ID] = block.Name
			}
		}
		if event.Type != "user" || block.Type != "tool_result" {
			continue
		}
		if call, found := events.shellCalls[block.ToolUseID]; found {
			delete(events.shellCalls, block.ToolUseID)
			if !block.IsError {
				events.recordShellResult(call, event.Result, when)
			}
		}
		wasAgent := events.pending[block.ToolUseID]
		called := events.calls[block.ToolUseID]
		delete(events.pending, block.ToolUseID)
		delete(events.calls, block.ToolUseID)
		if block.IsError {
			continue
		}
		if called == "" {
			continue
		}
		var result nativeTaskResult
		switch {
		case len(event.Result) > 0 && event.Result[0] == '{':
			if err := json.Unmarshal(event.Result, &result); err != nil {
				return err
			}
		case event.IsSidechain:
			sidechain, err := sidechainTaskResult(called, block.Content)
			if err != nil {
				return err
			}
			result = sidechain
		default:
			return errors.New("native task result has no activity metadata")
		}
		events.recordTaskResult(called, wasAgent, result, when)
	}
	return nil
}

func (events *claudeWorkerEvents) recordTaskResult(called string, wasAgent bool, result nativeTaskResult, when time.Time) {
	if wasAgent && result.Status == "teammate_spawned" && result.AgentID != "" {
		events.tasks[result.AgentID] = nativeTaskEvent{working: true, at: when}
		events.teammates[result.AgentID] = claudeTeammate{
			at: when, name: result.Name, team: result.TeamName, member: result.TeammateID, kind: result.AgentType,
			pane: result.PaneID != "" && result.PaneID != inProcessPane,
		}
	} else if wasAgent && result.Status == "async_launched" && result.AgentID != "" {
		events.tasks[result.AgentID] = nativeTaskEvent{working: true, at: when}
		events.startBackground(result.AgentID, true)
	} else if wasAgent && result.AgentID != "" {
		events.tasks[result.AgentID] = nativeTaskEvent{at: when}
	}
	if called == "TaskStop" && result.TaskID != "" {
		events.tasks[result.TaskID] = nativeTaskEvent{at: when}
	}
	if called == "SendMessage" && result.Success {
		for _, id := range []string{result.ResumedAgentID, result.RevivedAgentID} {
			if id != "" {
				events.tasks[id] = nativeTaskEvent{working: true, resumed: true, at: when}
			}
		}
	}
}

type nativeTaskResult struct {
	AgentID        string `json:"agentId"`
	Status         string `json:"status"`
	TaskID         string `json:"task_id"`
	Success        bool   `json:"success"`
	ResumedAgentID string `json:"resumedAgentId"`
	RevivedAgentID string `json:"revivedAgentId"`
	// A teammate spawn also names the teammate, its team, its member id
	// there, its agent type, and the tmux pane it runs in, or
	// inProcessPane for one inside the lead's process.
	Name       string `json:"name"`
	TeamName   string `json:"team_name"`
	TeammateID string `json:"teammate_id"`
	AgentType  string `json:"agent_type"`
	PaneID     string `json:"tmux_pane_id"`
}

// Stop reasons that end a turn, and those that continue it.
var (
	turnEnds  = []string{"end_turn", "stop_sequence", "max_tokens", "refusal"}
	turnSteps = []string{"tool_use", "pause_turn"}
)

// A fork's own transcript opens with its launch. The parent's transcript
// already records that launch with its metadata.
const forkStartedResult = "Fork started — that fork is you."

// An async launch names its agent only in prose meant for the model.
const asyncLaunchedPrefix = "Async agent launched"

// Claude Code writes toolUseResult only in the main transcript. A subagent's
// transcript (isSidechain) keeps just the tool_result content, so the
// activity is read from that content by tool name:
//   - TaskStop and SendMessage: the content is the same JSON object.
//   - Agent and Task: a subagent's call runs in the foreground, so its result
//     means the nested agent has returned and no task keeps working. The
//     fork's record of its own launch adds nothing either. An async launch
//     cannot be read and keeps the count unknown.
func sidechainTaskResult(called string, content json.RawMessage) (nativeTaskResult, error) {
	text, err := toolResultText(content)
	if err != nil {
		return nativeTaskResult{}, err
	}
	switch called {
	case "TaskStop", "SendMessage":
		var result nativeTaskResult
		if err := json.Unmarshal([]byte(text), &result); err != nil {
			return nativeTaskResult{}, fmt.Errorf("subagent %s result is not a JSON object: %w", called, err)
		}
		return result, nil
	case "Agent", "Task":
		if text == forkStartedResult {
			return nativeTaskResult{}, nil
		}
		if strings.HasPrefix(text, asyncLaunchedPrefix) {
			return nativeTaskResult{}, errors.New("subagent async launch has no activity metadata")
		}
		return nativeTaskResult{}, nil
	}
	return nativeTaskResult{}, fmt.Errorf("subagent %s result has no activity metadata", called)
}

// A tool_result's content is either a string or a list of blocks whose first
// text block carries the result.
func toolResultText(content json.RawMessage) (string, error) {
	if len(content) == 0 {
		return "", errors.New("tool result has no content")
	}
	if content[0] == '"' {
		var text string
		err := json.Unmarshal(content, &text)
		return text, err
	}
	if content[0] != '[' {
		return "", errors.New("tool result content is neither text nor blocks")
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &blocks); err != nil {
		return "", err
	}
	for _, block := range blocks {
		if block.Type == "text" {
			return block.Text, nil
		}
	}
	return "", errors.New("tool result content has no text block")
}

func notificationField(content, name string) string {
	_, after, found := strings.Cut(content, "<"+name+">")
	if !found {
		return ""
	}
	value, _, found := strings.Cut(after, "</"+name+">")
	if !found {
		return ""
	}
	return value
}

type claudeWorkerCache struct {
	startedAt int64
	logs      map[string]*nativeLog[claudeWorkerEvents]
}

// claudeWork is what a live session's task events say about its native
// subagents: which agents work, and which Agent or Task calls wait for
// their result, each a subagent that works.
type claudeWork struct {
	agents      map[string]nativeTaskEvent
	pending     map[string]bool
	mainWorking bool
	// teammates are the session's agent team members, each with whether
	// it works.
	teammates map[string]claudeTeammateState
}

// count is how many subagents work. One that waits on its own background
// work is listed and not counted.
func (work *claudeWork) count() int {
	count := len(work.pending)
	for _, agent := range work.agents {
		if agent.working {
			count++
		}
	}
	return count
}

func (work *claudeWork) anyWaiting() bool {
	for _, agent := range work.agents {
		if agent.waiting {
			return true
		}
	}
	return false
}

// claudeAgentStates settles what each task event leaves open: whether an
// agent that ended a turn finished or waits on background work it
// started. Claude Code notifies both as `completed` and tells them apart
// only in the notification's prose, so the agent's own transcript
// decides: the shells and subagents it started in the background, and
// whether each still runs. The note is believed only when that
// transcript traced none of the work as running at the notification, as
// with a Monitor, whose end no line records reliably. turns holds each
// agent's own transcript.
func claudeAgentStates(tasks map[string]nativeTaskEvent, turns map[string]*claudeWorkerEvents) map[string]nativeTaskEvent {
	states := make(map[string]nativeTaskEvent, len(tasks))
	settling := map[string]bool{}
	var settle func(id string) nativeTaskEvent
	settle = func(id string) nativeTaskEvent {
		if state, settled := states[id]; settled {
			return state
		}
		state := tasks[id]
		own := turns[id]
		// A stopped, failed or killed agent waits on nothing, and an agent
		// that waits on itself through its own subagents is left as told.
		if settling[id] {
			return state
		}
		if own == nil || (!state.working && !state.completed) {
			states[id] = state
			return state
		}
		settling[id] = true
		turn := own.own
		since := own.ownKnown && turn.at.After(state.at)
		switch {
		case state.completed && own.ownKnown && turn.working && !turn.at.Before(state.at):
			// Its background work reported and woke it; the parent hears
			// of that only when the new turn ends.
			state = nativeTaskEvent{working: true, resumed: true, at: turn.at}
		case state.completed || (since && !turn.working):
			waits, traced := false, false
			for task, agent := range own.background {
				end, ended := tasks[task]
				if agent {
					end = settle(task)
					ended = !end.working && !end.waiting
				}
				waits = waits || !ended
				traced = traced || !ended || end.at.After(state.at)
			}
			waits = waits || (state.saidWaiting && !traced)
			switch {
			case waits:
				state = nativeTaskEvent{waiting: true, at: state.at}
			case state.completed:
				state = nativeTaskEvent{at: state.at}
			}
		}
		delete(settling, id)
		states[id] = state
		return state
	}
	for id := range tasks {
		settle(id)
	}
	return states
}

func (s *Scanner) claudeWorkingSubagents(file string, session liveSession) *int {
	work, _ := s.claudeWorkOf(file, session)
	if work == nil {
		return nil
	}
	count := work.count()
	return &count
}

// claudeWorkOf reads a live session's task events, and those of its
// subagents, written since its process started. Nil when they cannot be
// read or the process start is unknown.
func (s *Scanner) claudeWorkOf(file string, session liveSession) (*claudeWork, []string) {
	dir := claudeSubagentsDir(file)
	files := []string{file}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, []string{dir}
	}
	agentOf := map[string]string{}
	for _, entry := range entries {
		if id, ok := claudeAgentID(entry); ok {
			path := filepath.Join(dir, entry.Name())
			files = append(files, path)
			agentOf[path] = id
		}
	}
	watch := append([]string{dir}, files...)
	// Without a process start time, old interrupted tasks cannot be separated
	// from this process's tasks. Keep the count unknown.
	if session.startedAt == 0 {
		return nil, watch
	}
	if s.claudeWorkers == nil {
		s.claudeWorkers = map[string]*claudeWorkerCache{}
	}
	kept := s.claudeWorkers[file]
	if kept == nil || kept.startedAt != session.startedAt {
		kept = &claudeWorkerCache{startedAt: session.startedAt, logs: map[string]*nativeLog[claudeWorkerEvents]{}}
		s.claudeWorkers[file] = kept
	}
	previousLogs := kept.logs
	kept.logs = make(map[string]*nativeLog[claudeWorkerEvents], len(files))
	spawned := map[string]claudeTeammate{}
	turns := map[string]nativeTaskEvent{}
	work := &claudeWork{agents: map[string]nativeTaskEvent{}, pending: map[string]bool{}, teammates: map[string]claudeTeammateState{}}
	for _, path := range files {
		if path != file {
			info, err := os.Stat(path)
			if err != nil {
				return nil, watch
			}
			if info.ModTime().UnixMilli() < session.startedAt {
				continue
			}
		}
		log, err := readNativeLog(path, previousLogs[path], newClaudeWorkerEvents, func(events *claudeWorkerEvents, line []byte) error {
			return events.visit(line, session.startedAt)
		})
		if err != nil {
			return nil, watch
		}
		kept.logs[path] = log
		if path == file {
			work.mainWorking = log.value.mainWorking
		} else if log.value.ownKnown {
			turns[agentOf[path]] = log.value.own
		}
		maps.Copy(spawned, log.value.teammates)
	}
	lead := strings.TrimSuffix(filepath.Base(file), ".jsonl")
	// The transcript is <config folder>/projects/<project>/<id>.jsonl.
	claudeDir := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	teams := map[string]map[string]claudeTeamMember{}
	members := map[string]claudeTeamMember{}
	stopped := map[string]bool{}
	for id, teammate := range spawned {
		if _, read := teams[teammate.team]; !read {
			team, known := s.claudeTeamOf(claudeDir, teammate.team, lead)
			if !known {
				return nil, append(watch, claudeTeamPath(claudeDir, teammate.team))
			}
			teams[teammate.team] = team
		}
		if member, listed := teams[teammate.team][teammate.member]; listed {
			members[id] = member
		} else {
			stopped[id] = true
		}
	}
	for _, team := range slices.Sorted(maps.Keys(teams)) {
		if path := claudeTeamPath(claudeDir, team); path != "" {
			watch = append(watch, path)
		}
	}
	stoppedCalls := map[string]bool{}
	if len(stopped) > 0 {
		parents := map[string]string{}
		calls := map[string]string{}
		for _, path := range files[1:] {
			id := agentOf[path]
			metaPath := filepath.Join(dir, "agent-"+id+".meta.json")
			watch = append(watch, metaPath)
			meta := s.claudeAgentMetaOf(metaPath)
			parents[id], calls[id] = meta.ParentAgentID, meta.ToolUseID
		}
		for id := range parents {
			for parent, left := parents[id], len(parents); parent != "" && left > 0; parent, left = parents[parent], left-1 {
				if stopped[parent] {
					stopped[id] = true
					break
				}
			}
		}
		for id := range stopped {
			if call := calls[id]; call != "" {
				stoppedCalls[call] = true
			}
		}
	}
	// A removed teammate can leave its own and its children's logs mid-turn.
	tasks := map[string]nativeTaskEvent{}
	for path, log := range kept.logs {
		if !stopped[agentOf[path]] {
			for call := range log.value.pending {
				if !stoppedCalls[call] {
					work.pending[call] = true
				}
			}
		}
		for id, event := range log.value.tasks {
			if stopped[id] {
				continue
			}
			previous, found := tasks[id]
			if !found || event.at.After(previous.at) || (event.at.Equal(previous.at) && !event.working) {
				tasks[id] = event
			}
		}
	}
	own := map[string]*claudeWorkerEvents{}
	for path, log := range kept.logs {
		if id, isAgent := agentOf[path]; isAgent {
			own[id] = &log.value
		}
	}
	maps.Copy(work.agents, claudeAgentStates(tasks, own))
	for id, member := range members {
		if stopped[id] {
			continue
		}
		state := claudeTeammateStateOf(spawned[id], member, tasks[id], turns[id])
		work.agents[id] = nativeTaskEvent{working: state.working}
		work.teammates[id] = state
	}
	return work, watch
}

// claudeSubagentsDir is the folder that holds a session's subagent
// transcripts, agent-<id>.jsonl, each beside its agent-<id>.meta.json.
func claudeSubagentsDir(file string) string {
	return strings.TrimSuffix(file, ".jsonl") + string(filepath.Separator) + "subagents"
}

// claudeAgentID is the agent id of a subagent transcript in that folder.
func claudeAgentID(entry os.DirEntry) (string, bool) {
	name := entry.Name()
	if entry.IsDir() || !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".jsonl") {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".jsonl"), true
}

// claudeAgentMeta is what Claude Code writes beside a subagent's
// transcript when it spawns one: the call's description and agent type,
// the id of the Agent or Task call that spawned it, and the subagent
// that did when one did. A teammate has no call id; it has a name, its
// team and its task kind instead.
type claudeAgentMeta struct {
	AgentType     string `json:"agentType"`
	Description   string `json:"description"`
	ToolUseID     string `json:"toolUseId"`
	ParentAgentID string `json:"parentAgentId"`
	Name          string `json:"name"`
	TeamName      string `json:"teamName"`
	TaskKind      string `json:"taskKind"`
}

// claudeAgentMetaOf reads a subagent's meta file, kept until it changes.
// A subagent without one, as older Claude Code versions write, or with
// one that cannot be read, has no description or type.
func (s *Scanner) claudeAgentMetaOf(path string) claudeAgentMeta {
	stamp := fileStamp(path)
	if kept, ok := s.claudeAgentMetas[path]; ok && kept.stamp == stamp {
		return kept.value
	}
	var meta claudeAgentMeta
	raw, err := os.ReadFile(path)
	if err == nil && json.Unmarshal(raw, &meta) != nil {
		meta = claudeAgentMeta{}
	}
	if s.claudeAgentMetas == nil {
		s.claudeAgentMetas = map[string]cached[claudeAgentMeta]{}
	}
	s.claudeAgentMetas[path] = cached[claudeAgentMeta]{stamp: stamp, value: meta}
	return meta
}

type claudeAgentTail struct {
	reply        string
	workingSince time.Time
	// ran is read from the transcript, since the meta file names an alias
	// such as sonnet, or inherit.
	ran runsOn
}

func (s *Scanner) claudeAgentTailOf(path string) claudeAgentTail {
	stamp := fileStamp(path)
	if kept, ok := s.claudeAgentTails[path]; ok && kept.stamp == stamp {
		return kept.value
	}
	tail := readClaudeAgentTail(path)
	if s.claudeAgentTails == nil {
		s.claudeAgentTails = map[string]cached[claudeAgentTail]{}
	}
	s.claudeAgentTails[path] = cached[claudeAgentTail]{stamp: stamp, value: tail}
	return tail
}

// toolResultTokens mark a user line that holds a tool result, as Claude
// Code writes it. Quotes inside a JSON string are escaped, so only the
// structure itself holds them. A tool result never changes the reply,
// and a large one is the costly part of a subagent transcript to decode.
var toolResultTokens = [][]byte{[]byte(`"type":"user"`), []byte(`"type":"tool_result"`)}

// readClaudeAgentTail reads the last claudeWindow bytes of a subagent
// transcript, and the last claudeReplyWindow when those hold no message
// of the subagent's own, as after a large tool result.
func readClaudeAgentTail(path string) claudeAgentTail {
	f, err := os.Open(path)
	if err != nil {
		return claudeAgentTail{}
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return claudeAgentTail{}
	}
	var replies claudeReplies
	var ran runsOn
	for _, window := range []int64{claudeWindow, claudeReplyWindow} {
		tail, err := readTail(f, info.Size(), window)
		if err != nil {
			return claudeAgentTail{}
		}
		replies, ran = claudeReplies{subagent: true}, runsOn{subagent: true}
		eachClaudeLineWithout(tail, toolResultTokens, func(line claudeLine) {
			replies.visit(line)
			ran.visit(line)
		})
		if replies.known || window >= info.Size() {
			break
		}
	}
	reply, _ := agentSaid(replies.message, replies.message, "")
	return claudeAgentTail{reply: reply, workingSince: replies.workingSince, ran: ran}
}

// claudeHelpers lists a live session's native subagents and teammates
// that have not finished: from its subagents folder, those work names
// working, those whose spawning call work names as waiting for its
// result, and those that wait on their own background work, then its
// pane teammates. A finished one is not listed. Nil work is unknown, and
// lists none.
func (s *Scanner) claudeHelpers(file string, work *claudeWork, seen map[string]bool) []helper {
	if work == nil || (work.count() == 0 && !work.anyWaiting()) {
		return nil
	}
	dir := claudeSubagentsDir(file)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	helpers := s.claudePaneHelpers(work)
	now := s.Now()
	for _, entry := range entries {
		// Only an id an open request can name is listed.
		id, ok := claudeAgentID(entry)
		if !ok || !ValidAgentID(id) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue // Removed since the folder was read.
		}
		metaPath := filepath.Join(dir, "agent-"+id+".meta.json")
		seen[metaPath] = true
		meta := s.claudeAgentMetaOf(metaPath)
		agent := work.agents[id]
		if !agent.working && !agent.waiting && (meta.ToolUseID == "" || !work.pending[meta.ToolUseID]) {
			continue
		}
		state := helperWorking
		if agent.waiting {
			state = helperWaiting
		}
		transcript := filepath.Join(dir, entry.Name())
		seen[transcript] = true
		tail := s.claudeAgentTailOf(transcript)
		started := tail.workingSince
		if agent.working && (started.IsZero() || agent.resumed && agent.at.After(started)) {
			started = agent.at
		}
		if agent.waiting {
			started = time.Time{}
		}
		h := helper{
			Tool: ToolClaude, ID: id, Kind: meta.AgentType, State: state,
			Title:        s.helperTitle(firstNonEmpty(meta.Description, meta.Name), ""),
			Reply:        s.shown.get(texts{reply: tail.reply}).reply,
			Model:        tail.ran.model,
			Effort:       tail.ran.effort,
			UpdatedAt:    stamp(info.ModTime()),
			WorkingSince: formatWorkingSince(started, now),
			Reach:        reachRows,
			name:         s.helperTitle(meta.Name, ""),
		}
		if meta.ParentAgentID != "" && meta.ParentAgentID != id && ValidAgentID(meta.ParentAgentID) {
			h.ParentID, h.Reach = meta.ParentAgentID, reachNested
		}
		helpers = append(helpers, h)
	}
	for i, h := range helpers {
		if h.Reach != reachNested {
			continue
		}
		if ancestors := ancestorsOf(helpers, h); len(ancestors) > 0 {
			helpers[i].ParentName = ancestors[0].shownName()
			continue
		}
		parentMeta := filepath.Join(dir, "agent-"+h.ParentID+".meta.json")
		seen[parentMeta] = true
		parent := s.claudeAgentMetaOf(parentMeta)
		helpers[i].ParentName = s.helperTitle(firstNonEmpty(parent.Name, parent.Description, parent.AgentType), "")
	}
	return sortedHelpers(helpers)
}

type codexWorker struct {
	ID               string `json:"id"`
	Source           string `json:"source"`
	Rollout          string `json:"rollout_path"`
	Cwd              string `json:"cwd"`
	Originator       string `json:"originator"`
	Name             string `json:"name"`
	Title            string `json:"title"`
	FirstUserMessage string `json:"first_user_message"`
	UpdatedAtMs      int64  `json:"updated_at_ms"`
}

const codexWorkersQuery = `SELECT id, source, rollout_path, coalesce(cwd, '') AS cwd, coalesce(originator, '') AS originator,
  coalesce(name, '') AS name, coalesce(title, '') AS title, coalesce(first_user_message, '') AS first_user_message,
  coalesce(updated_at_ms, 0) AS updated_at_ms
FROM threads WHERE thread_source = 'subagent' AND archived = 0`

// codexSpawn is how a Codex native subagent was spawned, from its
// thread's source. Older Codex versions name no nickname or role.
type codexSpawn struct {
	ParentID string `json:"parent_thread_id"`
	Nickname string `json:"agent_nickname"`
	Role     string `json:"agent_role"`
}

// codexSpawnOf reads a subagent thread's source. Codex names no parent
// for a string, such as "review", or for {"other": ...}: those are known
// but not linked. Any other form is not known, so a spawn stored under a
// new key never shows as zero working subagents.
func codexSpawnOf(source string) (spawn codexSpawn, linked, known bool) {
	var decoded struct {
		Subagent json.RawMessage `json:"subagent"`
	}
	if json.Unmarshal([]byte(source), &decoded) != nil || len(decoded.Subagent) == 0 {
		return codexSpawn{}, false, false
	}
	switch decoded.Subagent[0] {
	case '"':
		return codexSpawn{}, false, true
	case '{':
		var fields map[string]json.RawMessage
		if json.Unmarshal(decoded.Subagent, &fields) != nil {
			return codexSpawn{}, false, false
		}
		if raw, found := fields["thread_spawn"]; found {
			var spawn *codexSpawn
			if json.Unmarshal(raw, &spawn) != nil || spawn == nil {
				return codexSpawn{}, false, false
			}
			return *spawn, true, sessionIDPattern.MatchString(spawn.ParentID)
		}
		_, other := fields["other"]
		return codexSpawn{}, false, other
	}
	return codexSpawn{}, false, false
}

// codexWorkingSubagents sets, on each Codex row, the rollouts of the
// threads below it and how many native subagents under it work, and
// lists its direct subagents that work as helpers. A subagent works
// while a process holds its thread and its rollout says a turn runs. It
// returns the rollouts it read, and the rows that open each working
// subagent the way a Codex thread opens: one in a terminal switches to
// the process that holds it.
func (s *Scanner) codexWorkingSubagents(ctx context.Context, statePath string, conversations []Conversation, editor editorApp) ([]string, []Conversation) {
	workers, err := queryRows[codexWorker](ctx, s.SQLite, statePath, codexWorkersQuery)
	if err != nil {
		return nil, nil
	}
	parents := map[string]string{}
	spawns := map[string]codexSpawn{}
	byID := map[string]codexWorker{}
	locks := map[string]string{}
	var paths []string
	recognized := true
	for _, worker := range workers {
		spawn, linked, known := codexSpawnOf(worker.Source)
		if !known || !sessionIDPattern.MatchString(worker.ID) {
			recognized = false
			continue
		}
		if !linked {
			continue
		}
		parents[worker.ID] = spawn.ParentID
		spawns[worker.ID] = spawn
		byID[worker.ID] = worker
		if !recognized {
			continue
		}
		// A worker whose lock file is gone has no process holding it, and
		// lsof fails the whole call on a missing file, so it is not asked.
		lock := filepath.Join(s.Stores.CodexDir, "thread-writer-locks", worker.ID+".lock")
		if _, err := os.Stat(lock); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		locks[lock] = worker.ID
		paths = append(paths, lock)
	}
	s.codexThreadsBelow(conversations, workers, parents)
	if !recognized {
		return nil, nil // An unrecognized relationship must not become a zero count.
	}
	counts := map[string]int{}
	unknown := map[string]bool{}
	// working maps each subagent that works to the pid that holds it.
	working := map[string]int{}
	var watched []string
	if s.codexWorkers == nil {
		s.codexWorkers = map[string]*nativeLog[codexTurn]{}
	}
	holdersReadAt := s.Now()
	held, err := s.Processes.Holders(paths)
	if err != nil {
		return nil, nil // Running workers that cannot be listed must not become a zero count.
	}
	for lock, pid := range held {
		id := locks[lock]
		worker := byID[id]
		path, valid := s.codexRollout(worker.Rollout)
		var log *nativeLog[codexTurn]
		var readErr error
		if valid {
			watched = append(watched, path)
			log, readErr = readNativeLog(path, s.codexWorkers[id], func() codexTurn { return codexTurn{} }, readCodexTurnEvent)
			s.codexWorkers[id] = log
		}
		known := valid && readErr == nil && log.value.known
		if known && log.value.running {
			working[id] = pid
		}
		seen := map[string]bool{id: true}
		for parent := parents[id]; parent != "" && !seen[parent]; parent = parents[parent] {
			seen[parent] = true
			if !known {
				unknown[parent] = true
			} else if log.value.running {
				counts[parent]++
			}
		}
	}
	helpers := map[string][]helper{}
	now := s.Now()
	var rows []Conversation
	for _, worker := range workers {
		pid, isWorking := working[worker.ID]
		if !isWorking {
			continue // A finished subagent is not listed.
		}
		spawn := spawns[worker.ID]
		h := helper{
			Tool: ToolCodex, ID: worker.ID, Kind: spawn.Role, State: helperWorking,
			Title:        s.helperTitle(codexWorkerTitle(worker, spawn), worker.FirstUserMessage),
			UpdatedAt:    timeFromMillis(worker.UpdatedAtMs),
			WorkingSince: formatWorkingSince(s.codexWorkers[worker.ID].value.started, now),
			Reach:        reachCodexThreads,
			cpuRoot:      cpuRoot{pid: pid, observedAt: holdersReadAt},
		}
		// A subagent of a subagent is listed under the thread at the top,
		// naming the subagent that spawned it.
		root := codexRootOf(parents, worker.ID)
		if root != spawn.ParentID {
			h.ParentID = spawn.ParentID
		}
		helpers[root] = append(helpers[root], h)
		row := Conversation{Tool: ToolCodex, ID: worker.ID, Folder: worker.Cwd, UpdatedAt: timeFromMillis(worker.UpdatedAtMs), subagent: firstNonEmpty(h.shownName(), "Untitled subagent")}
		codexRoute(&row, codexThread{ID: worker.ID, Cwd: worker.Cwd, Originator: worker.Originator, Source: worker.Source}, editor)
		focusLive(&row, pid)
		rows = append(rows, row)
	}
	for i := range conversations {
		id := conversations[i].ID
		if !unknown[id] {
			count := counts[id]
			conversations[i].WorkingSubagents = &count
			conversations[i].Helpers = sortedHelpers(helpers[id])
		}
	}
	// The watched rollouts join the scan's stamp, which hashes them in
	// order, so they are sorted to keep an unchanged set's stamp stable.
	slices.Sort(watched)
	return watched, rows
}

// codexThreadsBelow sets, on each Codex row, the rollouts of every
// thread below it in the spawn chain. Each row walks down its own
// chain once, so a deep chain costs its length, and a thread seen
// before ends the walk, so a cycle does too.
func (s *Scanner) codexThreadsBelow(conversations []Conversation, workers []codexWorker, parents map[string]string) {
	children := map[string][]string{}
	threads := map[string]tokenSource{}
	for _, worker := range workers {
		parent, linked := parents[worker.ID]
		if !linked {
			continue
		}
		children[parent] = append(children[parent], worker.ID)
		if rollout, valid := s.codexRollout(worker.Rollout); valid {
			threads[worker.ID] = tokenSource{codex: true, path: rollout, written: time.UnixMilli(worker.UpdatedAtMs)}
		}
	}
	for i := range conversations {
		row := &conversations[i]
		queue := slices.Clone(children[row.ID])
		if len(queue) == 0 {
			continue
		}
		seen := map[string]bool{row.ID: true}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			if seen[id] {
				continue
			}
			seen[id] = true
			if thread, ok := threads[id]; ok {
				row.threadsBelow = append(row.threadsBelow, thread)
			}
			queue = append(queue, children[id]...)
		}
	}
}

// codexRootOf is the thread at the top of a subagent's spawn chain: the
// first one that is no subagent, or the last before a cycle.
func codexRootOf(parents map[string]string, id string) string {
	seen := map[string]bool{id: true}
	root := parents[id]
	for {
		parent, isSubagent := parents[root]
		if !isSubagent || seen[root] {
			return root
		}
		seen[root] = true
		root = parent
	}
}

// codexWorkerTitle is a subagent's own name or title. With neither, nor
// a first prompt to take one from, it is the nickname Codex gave it.
func codexWorkerTitle(worker codexWorker, spawn codexSpawn) string {
	title := firstNonEmpty(worker.Name, worker.Title)
	if title == "" && worker.FirstUserMessage == "" {
		return spawn.Nickname
	}
	return title
}

func formatWorkingSince(at, now time.Time) string {
	if at.IsZero() || at.After(now) {
		return ""
	}
	return stamp(at)
}
