package conversations

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// cursorReader's caches are used under the scan lock. Stamp reads live transcripts separately.
type cursorReader struct {
	agents      map[string]cached[cursorAgentMeta]
	transcripts map[string]cached[texts]
	// Looking up folders from a project slug walks down from the filesystem root.
	slugs   map[string][]string
	prompts map[string]cached[texts]

	liveMu          sync.Mutex
	liveTranscripts []string
}

// Cursor indexes its editor chats in the composerHeaders table of its
// global state database; the messages sit in the same database's
// cursorDiskKV table, which holds gigabytes and is only read by key.

var cursorIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// cursorHeader is one chat from composerHeaders: everything a row needs
// except its prompts.
type cursorHeader struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	CreatedAt   int64  `json:"created_at"`
	Recency     int64  `json:"recency"`
	Name        string `json:"name"`
	Folder      string `json:"folder"`
	Branch      string `json:"branch"`
	// Archived is 1 for a chat archived in Cursor, which keeps no time
	// for when.
	Archived int `json:"archived"`
}

// Chats with a name have messages; subagent chats are left out.
const cursorHeadersQuery = `SELECT composerId AS id, coalesce(workspaceId, '') AS workspace_id, createdAt AS created_at, recency,
  json_extract(value, '$.name') AS name,
  coalesce(json_extract(value, '$.workspaceIdentifier.uri.fsPath'), '') AS folder,
  coalesce(json_extract(value, '$.createdOnBranch'), '') AS branch, isArchived AS archived
FROM composerHeaders
WHERE isSubagent = 0 AND isArchived IN (0, 1) AND json_extract(value, '$.name') IS NOT NULL
ORDER BY recency DESC`

type cursorPrompts struct {
	ID    string `json:"id"`
	First string `json:"first_text"`
	Last  string `json:"last_text"`
	replyEnds
}

// cursorPromptsQuery finds the first and last user message of the given
// chats, and the agent's latest message with text after the last one.
// Older chats list their message headers inline; newer ones keep them in
// composerConvHeaders:<id>:<chunk> keys, ordered by the chunk's number.
// A header whose grouping lacks hasText is a tool call or thinking, so
// its bubble is not read. Each chat's headers are ranked in one pass:
// a subquery per chat and end costs five times as much on long chats.
var cursorPromptsQuery = `WITH chosen(composerId) AS (VALUES %s),
headers AS (
  SELECT c.composerId, -1 AS chunk, CAST(h.key AS INTEGER) AS seq, json_extract(h.value, '$.type') AS type, json_extract(h.value, '$.bubbleId') AS bubbleId
  FROM chosen c
  JOIN cursorDiskKV d ON d.key = 'composerData:' || c.composerId,
       json_each(d.value, '$.fullConversationHeadersOnly') h
  WHERE json_extract(h.value, '$.type') = 1 OR (json_extract(h.value, '$.type') = 2 AND coalesce(json_extract(h.value, '$.grouping.hasText'), json_type(h.value, '$.grouping') IS NULL))
  UNION ALL
  SELECT c.composerId, CAST(substr(k.key, length('composerConvHeaders:' || c.composerId || ':') + 1) AS INTEGER) AS chunk, CAST(h.key AS INTEGER) AS seq, json_extract(h.value, '$.type') AS type, json_extract(h.value, '$.bubbleId') AS bubbleId
  FROM chosen c
  JOIN cursorDiskKV k ON k.key >= 'composerConvHeaders:' || c.composerId || ':'
                     AND k.key <  'composerConvHeaders:' || c.composerId || ';',
       json_each(k.value) h
  WHERE json_extract(h.value, '$.type') = 1 OR (json_extract(h.value, '$.type') = 2 AND coalesce(json_extract(h.value, '$.grouping.hasText'), json_type(h.value, '$.grouping') IS NULL))
),
ranked AS (
  SELECT composerId, chunk, seq, type, bubbleId,
    row_number() OVER (PARTITION BY composerId, type ORDER BY chunk, seq) AS fromStart,
    row_number() OVER (PARTITION BY composerId, type ORDER BY chunk DESC, seq DESC) AS fromEnd
  FROM headers
),
prompts AS (
  SELECT composerId,
    max(CASE WHEN fromStart = 1 THEN bubbleId END) AS firstBubble,
    max(CASE WHEN fromEnd = 1 THEN bubbleId END) AS lastBubble,
    max(CASE WHEN fromEnd = 1 THEN chunk END) AS lastChunk,
    max(CASE WHEN fromEnd = 1 THEN seq END) AS lastSeq
  FROM ranked WHERE type = 1 GROUP BY composerId
),
replies AS (
  SELECT r.composerId, json_extract(b.value, '$.text') AS text,
    row_number() OVER (PARTITION BY r.composerId ORDER BY r.chunk DESC, r.seq DESC) AS fromEnd
  FROM ranked r
  LEFT JOIN prompts p ON p.composerId = r.composerId
  JOIN cursorDiskKV b ON b.key = 'bubbleId:' || r.composerId || ':' || r.bubbleId
  WHERE r.type = 2
    AND (p.lastBubble IS NULL OR r.chunk > p.lastChunk OR (r.chunk = p.lastChunk AND r.seq > p.lastSeq))
    AND coalesce(json_extract(b.value, '$.text'), '') <> ''
),
chats AS (SELECT DISTINCT composerId FROM headers)
SELECT c.composerId AS id,
  coalesce(json_extract(fb.value, '$.text'), '') AS first_text,
  coalesce(json_extract(lb.value, '$.text'), '') AS last_text,
  ` + replyEndsColumns(`coalesce(r.text, '')`) + `
FROM chats c
LEFT JOIN prompts p ON p.composerId = c.composerId
LEFT JOIN replies r ON r.composerId = c.composerId AND r.fromEnd = 1
LEFT JOIN cursorDiskKV fb ON fb.key = 'bubbleId:' || c.composerId || ':' || p.firstBubble
LEFT JOIN cursorDiskKV lb ON lb.key = 'bubbleId:' || c.composerId || ':' || p.lastBubble`

// scan lists Cursor's editor chats and cursor-agent chats. A
// machine may run cursor-agent with no editor, or with an editor whose
// index predates the chat headers, so its chats are listed either way.
func (r *cursorReader) scan(ctx context.Context, stores *Stores, sqlite SQLiteQuery, processes Processes, fill func(Conversation, texts) Conversation, opts ScanOptions) sourceResult {
	headers, note, err := cursorHeaders(ctx, stores.CursorDB, sqlite)
	if err != nil {
		r.setLiveTranscripts(nil)
		return needsSQLite(ToolCursor, "Reading Cursor chats needs the sqlite3 command")
	}

	open := cursorOpenChats(ctx, stores.CursorDB, sqlite, processes, headers)
	folders := map[string]bool{}
	listed := map[string]bool{}
	var editorChats []Conversation
	for _, header := range headers {
		if !cursorIDPattern.MatchString(header.ID) {
			continue
		}
		listed[header.ID] = true
		folders[header.Folder] = true
		editorChats = append(editorChats, Conversation{
			Tool: ToolCursor, App: AppIDE, ID: header.ID, Folder: header.Folder, Branch: header.Branch,
			StartedAt: timeFromMillis(header.CreatedAt), UpdatedAt: timeFromMillis(header.Recency), Live: open[header.ID], recency: header.Recency,
			Open:        Route{Kind: RouteLink, Label: "Open in Cursor", Link: "cursor://anysphere.cursor-deeplink/agent?id=" + header.ID},
			pending:     &texts{title: header.Name},
			appArchived: header.Archived == 1,
		})
	}
	if note == "" {
		forget(r.prompts, listed)
	}
	agentChats, agentIDs := r.agentChats(ctx, stores.CursorDir, sqlite, processes, fill, folders, opts.Within)
	if note != "" && len(agentChats) == 0 {
		result := missing(ToolCursor, note)
		result.inventories = provenBy(sourceCursorAgent, ToolCursor, filepath.Join(stores.CursorDir, "chats"), agentIDs)
		return result
	}
	result := found(ToolCursor, append(within(editorChats, opts.Within), within(agentChats, opts.Within)...))
	result.source.Note = note
	result.inventories = provenBy(sourceCursorAgent, ToolCursor, filepath.Join(stores.CursorDir, "chats"), agentIDs)
	return result
}

// cursorHeaders reads the editor's chat headers. The note says why
// there are none; the error is errNoSQLite, which stops every read.
func cursorHeaders(ctx context.Context, db string, sqlite SQLiteQuery) (headers []cursorHeader, note string, err error) {
	if _, err := os.Stat(db); err != nil {
		return nil, "No Cursor chat index at " + db, nil
	}
	headers, err = queryRows[cursorHeader](ctx, sqlite, db, cursorHeadersQuery)
	if errors.Is(err, errNoSQLite) {
		return nil, "", err
	}
	if err != nil {
		return nil, "Could not read Cursor's chat index", nil
	}
	return headers, "", nil
}

// Pass rows by value so the reader keeps their storage on the stack.
func (s *Scanner) fillCursor(c Conversation, t texts) Conversation {
	s.fill(&c, t)
	return c
}

// fillPending reads the prompts of the page's Cursor editor chats, the
// only rows whose prompts wait for a page: the store holds thousands.
// It also checks the replies of the page's cursor-agent chats.
func (s *Scanner) fillPending(ctx context.Context, page []Conversation) {
	prompts := s.cursor.editorPrompts(ctx, s.Stores.CursorDB, s.SQLite, pendingRows(page))
	for i := range page {
		c := &page[i]
		if c.pending != nil {
			t := prompts[c.ID]
			t.title = c.pending.title
			c.pending = nil
			s.fill(c, t)
		}
		if c.pendingReply != nil {
			s.fillReply(c, *c.pendingReply)
			c.pendingReply = nil
		}
	}
}

// searchAll keeps the rows whose shown text holds every word. A pending
// Cursor chat or reply is checked on its raw text first, a superset of
// what it shows, so only the chats that may match pay for the credential check;
// the match is then made on the shown text, so withheld text never matches.
func (s *Scanner) searchAll(ctx context.Context, all []Conversation, words []string) []Conversation {
	prompts := s.cursor.editorPrompts(ctx, s.Stores.CursorDB, s.SQLite, pendingRows(all))
	var maybe []Conversation
	for _, c := range all {
		if c.pending != nil {
			t := prompts[c.ID]
			t.title = c.pending.title
			if !holdsAll(searchText(c, c.renamed+"\n"+t.title, t.firstPrompt+"\n"+t.lastPrompt, replySearched(t)), words) {
				continue
			}
			c.pending = nil
			s.fill(&c, t)
		}
		if c.pendingReply != nil && holdsAll(searchText(c, asShown(c.Title), asShown(c.Prompt), replySearched(*c.pendingReply)), words) {
			s.fillReply(&c, *c.pendingReply)
			c.pendingReply = nil
		}
		maybe = append(maybe, c)
	}
	return matching(maybe, words)
}

// replySearched is the reply and question as the row shows them, before
// the credential check, so a search reads the words a person sees.
func replySearched(t texts) string {
	return replyLine(t.reply) + "\n" + replyLine(t.question)
}

func pendingRows(list []Conversation) []Conversation {
	var pending []Conversation
	for _, c := range list {
		if c.pending != nil {
			pending = append(pending, c)
		}
	}
	return pending
}

func withPrompts(t texts, prompts cursorPrompts) texts {
	t.firstPrompt, t.lastPrompt = cursorTyped(prompts.First), cursorTyped(prompts.Last)
	t.reply, t.question = prompts.said("")
	return t
}

var cursorQuery = regexp.MustCompile(`(?s)<user_query>(.*?)</user_query>`)

// cursorTyped is what the person typed in a Cursor prompt. Cursor puts
// timestamps, notifications and attachments beside <user_query> in the
// same text, so a prompt that has one keeps only what is inside it.
func cursorTyped(text string) string {
	typed, _ := cursorQueries(text)
	return typed
}

// cursorQueries returns what is inside the <user_query> blocks of text,
// or text itself when it has none. An injected block, such as rules that
// quote the tag, is no query.
func cursorQueries(text string) (string, bool) {
	if !strings.Contains(text, "<user_query>") {
		return text, false
	}
	found := cursorQuery.FindAllStringSubmatch(withoutInjected(text), -1)
	if len(found) == 0 {
		return text, false
	}
	queries := make([]string, len(found))
	for i, match := range found {
		queries[i] = match[1]
	}
	return strings.Join(queries, "\n"), true
}

var cursorWorkspacePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// cursorOpenChats returns the editor chats open right now: Cursor runs,
// a window shows the chat's folder, and that workspace has the chat
// selected. Each workspace keeps its selection in its own database.
func cursorOpenChats(ctx context.Context, db string, sqlite SQLiteQuery, processes Processes, headers []cursorHeader) map[string]bool {
	open := map[string]bool{}
	if !processes.AppRunning("Cursor") {
		return open
	}
	userDir := filepath.Dir(filepath.Dir(db))
	windows := openWindowFolders(filepath.Join(filepath.Dir(db), "storage.json"))
	workspaces := map[string]bool{}
	for _, header := range headers {
		if header.Folder != "" && windows[folderKey(header.Folder)] && cursorWorkspacePattern.MatchString(header.WorkspaceID) {
			workspaces[header.WorkspaceID] = true
		}
	}
	type selection struct {
		Value string `json:"value"`
	}
	for workspace := range workspaces {
		rows, err := queryRows[selection](ctx, sqlite, filepath.Join(userDir, "workspaceStorage", workspace, "state.vscdb"), `SELECT value FROM ItemTable WHERE key = 'composer.composerData'`)
		if err != nil || len(rows) == 0 {
			continue
		}
		var state struct {
			SelectedComposerIDs []string `json:"selectedComposerIds"`
		}
		if json.Unmarshal([]byte(rows[0].Value), &state) != nil {
			continue
		}
		for _, id := range state.SelectedComposerIDs {
			open[id] = true
		}
	}
	return open
}

// cursorPromptBatch bounds how many chats one prompts query names.
const cursorPromptBatch = 300

// editorPrompts reads the first and last prompt and the latest
// reply of the editor chats among list. A chat's texts are kept until
// its last activity time changes, so a search over thousands of chats
// queries only the ones that are new or changed. A chat open in Cursor
// is read on every call, and once more after it closes: nothing shows
// that Cursor moves that time when only the agent writes.
func (r *cursorReader) editorPrompts(ctx context.Context, db string, sqlite SQLiteQuery, list []Conversation) map[string]texts {
	if r.prompts == nil {
		r.prompts = map[string]cached[texts]{}
	}
	prompts := map[string]texts{}
	stamps := map[string]string{}
	var missing []string
	for _, c := range list {
		if c.App != AppIDE {
			continue
		}
		stamp, reusable := cursorPromptsStamp(c)
		if hit, ok := r.prompts[c.ID]; ok && reusable && hit.stamp == stamp {
			prompts[c.ID] = hit.value
			continue
		}
		stamps[c.ID] = stamp
		missing = append(missing, c.ID)
	}
	for start := 0; start < len(missing); start += cursorPromptBatch {
		batch := missing[start:min(start+cursorPromptBatch, len(missing))]
		values := make([]string, len(batch))
		for i, id := range batch {
			// Ids match cursorIDPattern, so they need no escaping.
			values[i] = "('" + id + "')"
		}
		rows, err := queryRows[cursorPrompts](ctx, sqlite, db, fmt.Sprintf(cursorPromptsQuery, strings.Join(values, ",")))
		if err != nil {
			continue
		}
		found := map[string]cursorPrompts{}
		for _, row := range rows {
			found[row.ID] = row
		}
		// A chat with no prompt rows is cached too, so it is not asked again.
		for _, id := range batch {
			prompts[id] = withPrompts(texts{}, found[id])
			r.prompts[id] = cached[texts]{stamp: stamps[id], value: prompts[id]}
		}
	}
	return prompts
}

// cursorPromptsStamp keys a chat's cached texts. A read made while the
// chat was open is never reused, even after it closes.
func cursorPromptsStamp(c Conversation) (stamp string, reusable bool) {
	if c.Live {
		return "live", false
	}
	return strconv.FormatInt(c.recency, 10), true
}

// cursorAgentMeta is the hex-encoded JSON under key "0" of a cursor-agent
// chat's store.db.
type cursorAgentMeta struct {
	AgentID   string `json:"agentId"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAt"`
}

// cursorAgentDefaultName is the name cursor-agent gives every chat.
const cursorAgentDefaultName = "New Agent"

// agentChats lists cursor-agent CLI chats. They live under
// chats/<md5 of the folder>/<chat id>, so the folder is found by
// hashing the folders Cursor's editor chats and the project use. ids
// maps every chat id the chats folder holds to its chat's folder, or is
// nil when a folder or a chat's store could not be read.
func (r *cursorReader) agentChats(ctx context.Context, dir string, sqlite SQLiteQuery, processes Processes, fill func(Conversation, texts) Conversation, folders map[string]bool, roots []string) (chats []Conversation, ids map[string]string) {
	root := filepath.Join(dir, "chats")
	stores, listedAll := listTree(root, 2, "store.db")
	if listedAll {
		ids = make(map[string]string, len(stores))
	}
	if len(stores) == 0 {
		r.setLiveTranscripts(nil)
		return nil, ids
	}
	byHash := map[string]string{}
	for folder := range folders {
		byHash[md5Hex(folder)] = folder
	}
	for _, root := range roots {
		byHash[md5Hex(root)] = root
	}
	r.addProjectFolders(dir, byHash, stores)
	if r.agents == nil {
		r.agents = map[string]cached[cursorAgentMeta]{}
		r.transcripts = map[string]cached[texts]{}
	}
	seen := map[string]bool{}
	transcripts := map[string]string{}
	for _, store := range stores {
		seen[store] = true
		meta, ok := r.agentMeta(ctx, sqlite, store)
		if ids != nil {
			// A chat's folder is named after its id; a store whose
			// metadata could not be read leaves the inventory unproven.
			folder := strings.TrimPrefix(filepath.Dir(store), root+string(filepath.Separator))
			ids[filepath.Base(folder)] = folder
			if ok {
				ids[meta.AgentID] = folder
			}
			if _, read := r.agents[store]; !read {
				ids = nil
			}
		}
		if !ok {
			continue
		}
		folder := byHash[filepath.Base(filepath.Dir(filepath.Dir(store)))]
		updated := modTime(store)
		transcript, path := r.agentTranscript(dir, meta.AgentID, seen)
		transcripts[store] = path
		title := meta.Name
		if title == cursorAgentDefaultName {
			title = ""
		}
		// cursor-agent finds a chat only under the folder it runs in, so
		// a chat whose folder is unknown gets no resume command.
		resume := ""
		if folder != "" {
			resume = resumeIn(folder, "cursor-agent --resume "+meta.AgentID)
		}
		c := Conversation{
			Tool: ToolCursor, App: AppCLI, ID: meta.AgentID, Folder: folder,
			StartedAt: timeFromMillis(meta.CreatedAt), UpdatedAt: updated,
			Open:  Route{Kind: RouteTerminal, Label: "Resume in Terminal", Command: resume},
			store: store,
		}
		c = fill(c, texts{title: title, firstPrompt: transcript.firstPrompt, lastPrompt: transcript.lastPrompt})
		if transcript.reply != "" || transcript.question != "" {
			c.pendingReply = &texts{reply: transcript.reply, question: transcript.question}
		}
		chats = append(chats, c)
	}
	if ctx.Err() == nil {
		forget(r.agents, seen)
		forget(r.transcripts, seen)
	}
	markLiveCursorAgentChats(dir, processes, chats)
	// A running chat's reply may reach its transcript before its store,
	// so the transcripts of running chats are among the files a Cursor
	// read depends on.
	var live []string
	for _, c := range chats {
		if c.Live && transcripts[c.store] != "" {
			live = append(live, transcripts[c.store])
		}
	}
	r.setLiveTranscripts(live)
	if ctx.Err() != nil {
		ids = nil
	}
	return chats, ids
}

func (r *cursorReader) setLiveTranscripts(transcripts []string) {
	r.liveMu.Lock()
	defer r.liveMu.Unlock()
	r.liveTranscripts = transcripts
}

func (r *cursorReader) appendLiveFiles(files []string) []string {
	r.liveMu.Lock()
	defer r.liveMu.Unlock()
	return append(files, r.liveTranscripts...)
}

// markLiveCursorAgentChats marks the chats a running cursor-agent has
// open. It keeps the chat's store.db open while the chat runs, and the
// file stays after it exits, so the test is whether a process still has
// it open. A running chat switches to its terminal, since a second
// resume would compete with it.
func markLiveCursorAgentChats(dir string, processes Processes, chats []Conversation) {
	if len(chats) == 0 {
		return
	}
	chatOf := map[string]int{}
	for i, c := range chats {
		chatOf[c.store] = i
	}
	// One read of the chats folder, however many chats it keeps. See BenchmarkHolders.
	chatsDir := filepath.Join(dir, "chats")
	held, err := processes.HoldersUnder(chatsDir)
	var unseen map[string]bool
	if err == nil {
		stores := make([]string, 0, len(chatOf))
		for store := range chatOf {
			stores = append(stores, store)
		}
		unseen = outOfSight(chatsDir, stores, held)
	}
	for i := range chats {
		chats[i].liveRead = err == nil && !unseen[chats[i].store]
		chats[i].liveUnknown = !chats[i].liveRead
	}
	for store, pid := range held {
		i, ok := chatOf[store]
		if !ok {
			continue
		}
		c := &chats[i]
		c.Live = true
		c.process = &liveProcess{PID: pid}
		c.Open = Route{Kind: RouteFocus, Label: "Open in Terminal", Command: c.Open.Command}
	}
}

// agentMeta reads the chat's metadata from its store.db, or from
// the cache while the store and its WAL are unchanged. A store without
// usable metadata is cached too, so it is not queried again; a failed
// query is not, since sqlite3 may fail only for now.
func (r *cursorReader) agentMeta(ctx context.Context, sqlite SQLiteQuery, store string) (cursorAgentMeta, bool) {
	stamp := fileStamp(store, store+"-wal")
	if entry, ok := r.agents[store]; ok && entry.stamp == stamp {
		return entry.value, entry.value.AgentID != ""
	}
	rows, err := queryRows[cursorAgentMetaRow](ctx, sqlite, store, `SELECT value FROM meta WHERE key = '0'`)
	if err != nil {
		delete(r.agents, store)
		return cursorAgentMeta{}, false
	}
	meta := decodeCursorAgentMeta(rows)
	r.agents[store] = cached[cursorAgentMeta]{stamp: stamp, value: meta}
	return meta, meta.AgentID != ""
}

type cursorAgentMetaRow struct {
	Value string `json:"value"`
}

// decodeCursorAgentMeta returns the metadata in rows, or none when it
// is missing or its id is not a plain chat id.
func decodeCursorAgentMeta(rows []cursorAgentMetaRow) cursorAgentMeta {
	var meta cursorAgentMeta
	if len(rows) == 0 {
		return meta
	}
	decoded, err := hex.DecodeString(rows[0].Value)
	if err != nil || json.Unmarshal(decoded, &meta) != nil || !cursorIDPattern.MatchString(meta.AgentID) {
		return cursorAgentMeta{}
	}
	return meta
}

// cursorAgentLine is one line of a cursor-agent transcript.
type cursorAgentLine struct {
	Role    string `json:"role"`
	Message struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
}

// agentTranscript reads the first and last prompt from the chat's
// transcript, where cursor-agent wraps what was typed in <user_query>,
// and the agent's latest message after the last prompt, or all of them
// from the cache while the transcript is unchanged. It adds the
// transcript to seen and returns its path.
func (r *cursorReader) agentTranscript(dir, id string, seen map[string]bool) (texts, string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "projects", "*", "agent-transcripts", id, id+".jsonl"))
	if len(matches) == 0 {
		return texts{}, ""
	}
	transcript := matches[0]
	seen[transcript] = true
	stamp := fileStamp(transcript)
	if entry, ok := r.transcripts[transcript]; ok && entry.stamp == stamp {
		return entry.value, transcript
	}
	info, err := os.Stat(transcript)
	if err != nil {
		return texts{}, transcript
	}
	head, tail, err := readEnds(transcript, info.Size(), claudeWindow)
	if err != nil {
		return texts{}, transcript
	}
	var kept texts
	if prompts, _ := cursorAgentLines(head); len(prompts) > 0 {
		kept.firstPrompt = prompts[0]
	}
	prompts, message := cursorAgentLines(tail)
	// A tail cut inside a long final message holds neither.
	if len(prompts) == 0 && message == "" {
		if lines, ok := lookBack(transcript, info.Size()); ok {
			prompts, message = cursorAgentLines(lines)
		}
	}
	if len(prompts) > 0 {
		kept.lastPrompt = prompts[len(prompts)-1]
	}
	kept.reply, kept.question = agentSaid(message, message, "")
	r.transcripts[transcript] = cached[texts]{stamp: stamp, value: kept}
	return kept, transcript
}

// cursorAgentLines returns the prompts in data and the agent's latest
// message after the last of them.
func cursorAgentLines(data []byte) (prompts []string, message string) {
	for _, raw := range bytes.Split(data, []byte("\n")) {
		var line cursorAgentLine
		if json.Unmarshal(raw, &line) != nil {
			continue
		}
		var said []string
		for _, part := range line.Message.Content {
			switch {
			case part.Type != "text":
			case line.Role == "user":
				if typed, ok := cursorQueries(part.Text); ok {
					prompts = append(prompts, typed)
					message = ""
				}
			case line.Role == "assistant" && strings.TrimSpace(part.Text) != "":
				said = append(said, part.Text)
			}
		}
		if len(said) > 0 {
			message = strings.Join(said, "\n")
		}
	}
	return prompts, message
}

// cached is a value read from files, kept while their fileStamp holds.
type cached[T any] struct {
	stamp string
	value T
}

// fileStamp tells whether files changed, by their sizes and modification times.
func fileStamp(paths ...string) string {
	var stamp strings.Builder
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil {
			fmt.Fprintf(&stamp, "%d@%d;", info.Size(), info.ModTime().UnixNano())
		} else {
			stamp.WriteString("-;")
		}
	}
	return stamp.String()
}

// forget drops the entries of files a full scan no longer found.
func forget[T any](cache map[string]cached[T], seen map[string]bool) {
	for path := range cache {
		if !seen[path] {
			delete(cache, path)
		}
	}
}

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func modTime(path string) string {
	newest := time.Time{}
	for _, file := range []string{path, path + "-wal"} {
		if info, err := os.Stat(file); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	if newest.IsZero() {
		return ""
	}
	return newest.UTC().Format(time.RFC3339)
}

var cursorSlugGap = regexp.MustCompile(`[^A-Za-z0-9]+`)

// cursorSlug is how cursor-agent names a folder's project under
// ~/.cursor/projects: each run of other characters than letters and
// digits becomes one hyphen.
func cursorSlug(path string) string {
	return strings.Trim(cursorSlugGap.ReplaceAllString(path, "-"), "-")
}

// cursorSlugReads bounds the folders read to turn one slug back into a
// path, since a slug may match several.
const cursorSlugReads = 64

// addProjectFolders adds to byHash the folders of the chats in
// stores that it does not name yet. A slug cannot be turned back into a
// path, so the folders that give it are found by walking down from the
// root, and one is kept only when its hash names a chat's folder.
func (r *cursorReader) addProjectFolders(dir string, byHash map[string]string, stores []string) {
	if runtime.GOOS == "windows" {
		return
	}
	unknown := map[string]bool{}
	for _, store := range stores {
		if hash := filepath.Base(filepath.Dir(filepath.Dir(store))); byHash[hash] == "" {
			unknown[hash] = true
		}
	}
	if len(unknown) == 0 {
		return
	}
	projects, _ := os.ReadDir(filepath.Join(dir, "projects"))
	if r.slugs == nil {
		r.slugs = map[string][]string{}
	}
	for _, project := range projects {
		slug := project.Name()
		folders, ok := r.slugs[slug]
		if !ok {
			reads := cursorSlugReads
			folders = slugFolders(string(filepath.Separator), slug, &reads)
			r.slugs[slug] = folders
		}
		for _, folder := range folders {
			if hash := md5Hex(folder); unknown[hash] {
				byHash[hash] = folder
			}
		}
	}
}

// slugFolders lists the folders under dir whose path below it gives
// rest as a slug.
func slugFolders(dir, rest string, reads *int) []string {
	if rest == "" {
		return []string{dir}
	}
	if *reads <= 0 {
		return nil
	}
	*reads--
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var found []string
	for _, entry := range entries {
		name := cursorSlug(entry.Name())
		after, ok := strings.CutPrefix(rest, name)
		if name == "" || !ok || (after != "" && after[0] != '-') {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			continue
		}
		found = append(found, slugFolders(path, strings.TrimPrefix(after, "-"), reads)...)
	}
	return found
}
