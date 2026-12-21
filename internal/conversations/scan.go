package conversations

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/shellquote"
)

// pageSpan is how far back one page of the list reaches.
const pageSpan = 7 * 24 * time.Hour

// Stores locates each tool's conversation store.
type Stores struct {
	Home string
	// ClaudeDir is Claude Code's config folder (CLAUDE_CONFIG_DIR or ~/.claude).
	ClaudeDir string
	// ClaudeDirs are the Claude Code config folders the home config
	// lists, one per account, read in place of ClaudeDir. Empty reads
	// ClaudeDir alone.
	ClaudeDirs []string
	// CodexDir is Codex's home (CODEX_HOME or ~/.codex).
	CodexDir string
	// CursorDB is Cursor's global state database, which indexes its chats.
	CursorDB string
	// CursorDir is ~/.cursor, which holds cursor-agent chats and extensions.
	CursorDir string
	// ClaudeAppDir is the Claude desktop app's data folder, whose web
	// storage caches the person's chats and Cowork tasks.
	ClaudeAppDir string
}

// DefaultStores finds the stores for the current user and OS.
func DefaultStores() Stores {
	home, _ := os.UserHomeDir()
	claude := os.Getenv("CLAUDE_CONFIG_DIR")
	if claude == "" {
		claude = filepath.Join(home, ".claude")
	}
	codex := os.Getenv("CODEX_HOME")
	if codex == "" {
		codex = filepath.Join(home, ".codex")
	}
	return Stores{
		Home:         home,
		ClaudeDir:    claude,
		CodexDir:     codex,
		CursorDB:     filepath.Join(cursorUserDir(home), "globalStorage", "state.vscdb"),
		CursorDir:    filepath.Join(home, ".cursor"),
		ClaudeAppDir: claudeAppDir(home),
	}
}

// ScannedClaudeDirs are the Claude Code config folders a scan reads.
func (s Stores) ScannedClaudeDirs() []string {
	if len(s.ClaudeDirs) > 0 {
		return s.ClaudeDirs
	}
	return []string{s.ClaudeDir}
}

// claudeConfigEnv is the CLAUDE_CONFIG_DIR a command for a session of
// dir sets: dir, when the home config lists folders and dir is not
// Claude Code's default. A session of the default folder gets none, so
// it keeps reading ~/.claude.json, which the variable would move.
func (s Stores) claudeConfigEnv(dir string) string {
	if len(s.ClaudeDirs) == 0 || DefaultClaudeDir(s.Home, dir) {
		return ""
	}
	return dir
}

// DefaultClaudeDir reports whether dir is <home>/.claude, Claude Code's
// own folder when CLAUDE_CONFIG_DIR is unset, written as is or through
// a link.
func DefaultClaudeDir(home, dir string) bool {
	own := filepath.Join(home, ".claude")
	if filepath.Clean(dir) == own {
		return true
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	ownResolved, err := filepath.EvalSymlinks(own)
	return err == nil && resolved == ownResolved
}

// claudeConfigTag names dir on its rows, with home written as ~, when
// the home config lists more than one folder.
func (s Stores) claudeConfigTag(dir string) string {
	if len(s.ClaudeDirs) < 2 {
		return ""
	}
	if rel, ok := filealias.PathBelow(s.Home, dir); ok && rel != "." {
		return "~" + string(filepath.Separator) + rel
	}
	return dir
}

func claudeAppDir(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude")
	case "windows":
		return filepath.Join(os.Getenv("APPDATA"), "Claude")
	default:
		return filepath.Join(home, ".config", "Claude")
	}
}

func cursorUserDir(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User")
	case "windows":
		return filepath.Join(os.Getenv("APPDATA"), "Cursor", "User")
	default:
		return filepath.Join(home, ".config", "Cursor", "User")
	}
}

// Scanner reads the stores. It keeps what it parsed from each Claude
// Code file and cursor-agent chat until the file changes, so a refresh
// rereads only new chats.
type Scanner struct {
	Stores         Stores
	SQLite         SQLiteQuery
	Processes      Processes
	Now            func() time.Time
	shellStops     atomic.Uint64
	stoppingShells sync.Map
	shellSignal    func(int, bool) error
	shellWait      func(context.Context, time.Duration) error
	// stoppingSessions and sessionSignal serve StopSession as the shell
	// fields serve StopShell.
	stoppingSessions sync.Map
	sessionSignal    func(int, bool) error
	// MarksPath is the file that keeps the person's seen and completed
	// marks. Empty keeps none.
	MarksPath string
	// ReadOnly reads the marks and remembered tabs, without their lock,
	// and writes or creates neither file, for a one-shot reader.
	ReadOnly bool
	// Cloud lists the Claude Code sessions that run at claude.ai/code.
	// Nil reads none, and nothing leaves this machine.
	Cloud CloudSessions
	// CodexCloud lists the Codex threads that run in the Codex cloud.
	// Nil reads none.
	CodexCloud CloudSessions

	mu               sync.Mutex
	claude           map[string]claudeCacheEntry
	claudeWorkers    map[string]*claudeWorkerCache
	claudeAgentMetas map[string]cached[claudeAgentMeta]
	// claudeAgentTails are subagents' latest messages and turn starts, by transcript.
	claudeAgentTails map[string]cached[claudeAgentTail]
	codexWorkers     map[string]*nativeLog[codexTurn]
	// codexRan holds the model and effort of the rollouts pages showed.
	codexRan    map[string]cached[codexRanEntry]
	cursor      cursorReader
	claudeApp   cached[claudeAppRead]
	shown       shownCache
	keptSources map[Tool]keptSource
	keptClouds  map[Tool]*keptCloud
	// sharedClouds maps the mark key of each shared row of the last read
	// to the cloud id it took in, so a mark on it reaches both.
	sharedClouds map[string]string
	// twins holds, by mark key, the cloud twin each local session took
	// in while it ran; see followTwins.
	twins map[string]twin
	// appArchives holds, by mark key, the conversations their own app
	// keeps archived; see stillAppArchived.
	appArchives map[string]appArchive
	// claudeChatsSeen holds, by id, the Claude app chats an earlier read
	// found in the app's cached list; see claudeChatsGone.
	claudeChatsSeen map[string]Conversation
	// search holds the latest search's matches for its later pages.
	search keptSearch

	cpuMu      sync.Mutex
	cpu        cpuUsageCache
	cpuReads   uint64
	cpuApplied uint64

	tokensMu sync.Mutex
	tokens   tokenCache

	// lastReadMu guards lastRead apart from mu: an open reads it without
	// waiting for a scan to end.
	lastReadMu sync.Mutex
	lastRead   keptRead
	// readsBegun counts the reads that began, under lastReadMu.
	readsBegun uint64

	// openingMu guards opening, apart from mu and the marks lock: an open
	// takes it only to join or leave the list.
	openingMu sync.Mutex
	// opening holds, by mark key, the open in progress for each chat, so
	// a second open of the same chat waits for it instead of resuming the
	// chat a second time.
	opening map[string]*sharedOpen

	// rolloutsMu guards Codex rollout and Claude worker paths apart
	// from mu: Stamp reads them without waiting for a scan to end.
	rolloutsMu sync.Mutex
	// codexLiveRollouts are the rollouts of the Codex threads a process
	// had loaded at the last read.
	codexLiveRollouts []string
	// Native Claude worker logs and their folders, including folders that do
	// not exist yet, so a worker launch or completion invalidates the stamp.
	claudeWorkerFiles []string

	// betweenReads runs between the two reads Delete makes of a session's
	// files, where a resumed session can write; nil runs nothing.
	betweenReads func()

	// tabChatsMu guards tabChats apart from mu: a tab name sync reads
	// them after the scan, without waiting for the next one.
	tabChatsMu sync.Mutex
	tabChats   tabChats
	// tabSyncMu keeps a second tab name sync from starting while one
	// runs, and guards tabReadsPaused.
	tabSyncMu sync.Mutex
	// tabReadsPaused holds, by app, until when its tabs are not read.
	tabReadsPaused map[string]time.Time

	// scanningSince is when the holder of mu took it, in Unix
	// nanoseconds; zero while none holds it. It is read without mu.
	scanningSince atomic.Int64
}

// NewScanner reads the current user's stores with the system sqlite3
// and process table.
func NewScanner() *Scanner {
	return &Scanner{Stores: DefaultStores(), SQLite: RunSQLite, Processes: SystemProcesses{}, Now: time.Now, MarksPath: DefaultMarksPath()}
}

// ScanOptions narrow and shape one scan.
type ScanOptions struct {
	// CPU follows verified pane teammates for a view that will measure CPU.
	CPU bool
	// StuckShellAfter is the age at which a Claude Code shell needs attention. Nil uses the default and zero disables it.
	StuckShellAfter *time.Duration
	// Editor is the editor chosen in Settings; extension links use its scheme.
	Editor string
	// Within keeps only conversations whose folder is inside one of
	// these folders. Empty keeps every conversation.
	Within []string
	// Before asks for the page of conversations last written before
	// this time. Zero asks for the first page: the open conversations,
	// the ones that need the person, and the past week.
	Before time.Time
	// Query keeps the conversations of every age whose shown text holds
	// each of its words; the pages then hold only those.
	Query string
	// Tool keeps one tool's conversations; empty keeps all three.
	Tool Tool
	// NeedsYou names sessions that need the person for a reason the
	// stores do not hold, such as a file claim conflict. The first page
	// holds them, and View.NeedsYou counts each listed one once.
	NeedsYou []Ref
}

// Scan returns one page of conversations, newest first. The first page
// holds every open conversation, every one that needs the person, and
// the week before now; each later
// page holds the week before its Before time, reaching further back
// past weeks with no conversation, so a page is never empty while older
// ones remain. View.Next asks for the following page.
func (s *Scanner) Scan(ctx context.Context, opts ScanOptions) View {
	return s.scan(ctx, opts, nil)
}

// ScanStamped is Scan for a caller that took stamp just before. A
// search keys its read on stamp instead of stamping the stores again,
// so its rows are as fresh as stamp: a write made after it shows on
// the next request, whose stamp differs.
func (s *Scanner) ScanStamped(ctx context.Context, opts ScanOptions, stamp StoreStamp) View {
	return s.scan(ctx, opts, &stamp)
}

// ScanningSince is when the running scan, or the open, mark or delete
// that reads the stores, began; zero while none runs. Each waits for
// the one before, so one that never ends holds every later scan, and
// this time only grows older.
func (s *Scanner) ScanningSince() time.Time {
	if at := s.scanningSince.Load(); at != 0 {
		return time.Unix(0, at)
	}
	return time.Time{}
}

// lock takes mu and notes when, for ScanningSince.
func (s *Scanner) lock() {
	s.mu.Lock()
	s.held()
}

// held notes that mu was taken now.
func (s *Scanner) held() { s.scanningSince.Store(time.Now().UnixNano()) }

// unlock releases mu taken with lock or noted with held.
func (s *Scanner) unlock() {
	s.scanningSince.Store(0)
	s.mu.Unlock()
}

func (s *Scanner) scan(ctx context.Context, opts ScanOptions, stamp *StoreStamp) View {
	s.lock()
	defer s.unlock()
	words := queryWords(opts.Query)
	first := opts.Before.IsZero()
	read, kept := s.searchRead(ctx, opts, words, first, stamp)
	if !kept {
		defer s.shown.finish()
	}
	all := read.all
	to := opts.Before
	if first {
		// Next is written in whole seconds, so the page boundary must be too.
		to = s.Now().Truncate(time.Second)
	}
	pinned := make(map[Ref]bool, len(opts.NeedsYou))
	for _, ref := range opts.NeedsYou {
		pinned[ref] = true
	}
	page, from, more := weekPage(all, to, first, pinned)
	s.fillPending(ctx, page)
	s.codexRanOnPage(page)
	sortNewestFirst(page)

	s.cpuReads++
	view := View{
		SchemaVersion: SchemaVersion, GeneratedAt: s.Now().UTC().Format(time.RFC3339),
		From: from.UTC().Format(time.RFC3339), To: to.UTC().Format(time.RFC3339),
		Tools: []Source{}, Conversations: page,
		cpuRoots:     maps.Clone(read.cpuRoots),
		cpuRead:      s.cpuReads,
		tokenSources: maps.Clone(read.tokenSources),
	}
	view.NeedsYou, view.PermissionWaits = read.needsYou, read.waits
	view.Pinned = pinned
	for ref := range pinned {
		if read.calm[ref] {
			view.NeedsYou++
		}
	}
	if read.marksErr != nil {
		view.MarksNote = "Seen and completed marks are unavailable: " + read.marksErr.Error()
	}
	view.CloudNote = read.cloudNote
	if more {
		view.Next = view.From
	}
	if len(words) > 0 {
		matches := len(all)
		view.Matches = &matches
	}
	for _, source := range read.sources {
		for _, c := range page {
			if c.Tool == source.Tool {
				source.Shown++
			}
		}
		view.Tools = append(view.Tools, source)
	}
	if view.Conversations == nil {
		view.Conversations = []Conversation{}
	}
	return view
}

// keptSearch is what one read of every store gave a scan: the rows it
// keeps, with the sources and notes the view reports.
type keptSearch struct {
	// key names the search and the stamp of the files it read; empty
	// for a read that is not kept.
	key      string
	all      []Conversation
	sources  []Source
	needsYou int
	// calm holds the listed rows that needsYou leaves out.
	calm      map[Ref]bool
	waits     []Conversation
	marksErr  error
	cloudNote string
	cpuRoots  map[Ref]cpuRoot
	// tokenSources holds the record of tokens of every row, before the
	// tool filter, so today's total covers each one.
	tokenSources map[Ref]tokenSource
}

// searchRead reads every store and keeps the rows opts asks for. A
// search's later page takes the rows its first page read while Stamp
// holds, so reading the weeks of one search one after the other reads
// the stores once, as long as nothing changed between them. A kept read
// leaves the shown texts cache alone: one week's texts could replace a
// large store's. Otherwise searchRead starts that cache and the caller
// finishes it.
func (s *Scanner) searchRead(ctx context.Context, opts ScanOptions, words []string, first bool, stamp *StoreStamp) (read keptSearch, kept bool) {
	var key string
	var files []string
	var stores string
	search := shapeOf(opts) + "\x00" + string(opts.Tool) + "\x00" + opts.Query
	if len(words) > 0 {
		// Taken before the read, like the server's list tag: a write made
		// during the read changes it, and the next page reads again.
		if stamp != nil {
			files, stores = stamp.files, stamp.stores
		} else {
			files = s.storeFiles()
			stores = fileStamp(files...)
		}
		key = s.stampOf(files, stores) + "\x00" + search
		if !first && s.search.key == key {
			return s.search, true
		}
	}
	s.shown.start()
	startedAt := s.Now()
	results, cloudNote := s.readAll(ctx, opts)
	needsYou, marksErr := s.applyMarks(results, startedAt, ctx.Err() == nil)
	if ctx.Err() == nil {
		s.keepTabChats(opts, results)
	}
	read = keptSearch{needsYou: needsYou, calm: map[Ref]bool{}, marksErr: marksErr, cloudNote: cloudNote}
	for _, result := range results {
		for _, c := range result.conversations {
			if pid := c.workingPID(); pid > 0 || c.Tool == ToolCodex && c.workingLocalForCPU() {
				if read.cpuRoots == nil {
					read.cpuRoots = make(map[Ref]cpuRoot)
				}
				root := cpuRoot{pid: pid, observedAt: c.readAt, codex: c.Tool == ToolCodex}
				for _, helper := range c.Helpers {
					if helper.cpuRoot.pid > 0 {
						child := helper.cpuRoot
						child.codex = helper.Tool == ToolCodex
						root.helpers = append(root.helpers, child)
					}
				}
				read.cpuRoots[Ref{Tool: c.Tool, ID: c.ID}] = root
			}
			if source, ok := tokenSourceOf(c); ok {
				if read.tokenSources == nil {
					read.tokenSources = make(map[Ref]tokenSource)
				}
				read.tokenSources[Ref{Tool: c.Tool, ID: c.ID}] = source
			}
			if !needsPerson(c.State) {
				read.calm[Ref{Tool: c.Tool, ID: c.ID}] = true
			}
			_, waits := c.PermissionWait()
			if _, asks := c.QuestionWait(); asks && c.Tool == ToolClaude {
				waits = true
			}
			if waits && c.Live {
				read.waits = append(read.waits, c)
			}
		}
		if opts.Tool == "" || result.source.Tool == opts.Tool {
			read.all = append(read.all, result.conversations...)
		}
		result.source.Count = len(result.conversations)
		read.sources = append(read.sources, result.source)
	}
	if len(words) > 0 {
		if work, ok := parseWorkSearch(strings.TrimSpace(opts.Query)); ok {
			read.all = s.searchWork(ctx, read.all, work)
		} else {
			read.all = s.searchAll(ctx, read.all, words)
		}
		read.key = key
		// The read itself writes the marks and finds the files of workers
		// that went live. When no store file changed meanwhile, the stamp
		// after it names what it read, so the next page takes it.
		if fileStamp(files...) == stores {
			read.key = s.Stamp() + "\x00" + search
		}
		// A canceled read may miss rows, so no later page takes it.
		if ctx.Err() != nil {
			read.key = ""
		}
		s.search = read
	}
	return read, false
}

// Find returns one conversation of any age from a fresh read.
func (s *Scanner) Find(ctx context.Context, tool Tool, id string, opts ScanOptions) (Conversation, bool) {
	return s.find(ctx, tool, id, opts, false)
}

func (s *Scanner) FindRefs(ctx context.Context, opts ScanOptions, refs ...Ref) map[Ref]Conversation {
	return s.FindRefsRead(ctx, opts, refs...).Rows
}

// RecentRefs uses the last completed scan without rereading the stores.
func (s *Scanner) RecentRefs(opts ScanOptions, refs ...Ref) map[Ref]Conversation {
	read, ok := s.RecentRefsRead(opts, refs...)
	if !ok {
		return nil
	}
	return read.Rows
}

// RefsRead is what one read found for some refs: their rows, the tools
// whose store it listed completely, and the refs whose files that
// listing holds even when no row came of them, such as a transcript that
// could not be opened. A ref with no row is gone only when its tool is
// complete and its files were not listed; otherwise it is unknown.
type RefsRead struct {
	Rows     map[Ref]Conversation
	Complete map[Tool]bool
	Listed   map[Ref]bool
}

// FindRefsRead rereads the stores for refs.
func (s *Scanner) FindRefsRead(ctx context.Context, opts ScanOptions, refs ...Ref) RefsRead {
	s.lock()
	defer s.unlock()
	results, _ := s.readAll(ctx, opts)
	return refsRead(results, refs)
}

// RecentRefsRead uses the last completed scan without rereading the stores.
func (s *Scanner) RecentRefsRead(opts ScanOptions, refs ...Ref) (RefsRead, bool) {
	results, ok := s.readSince(opts, busyReuseSpan)
	if !ok {
		return RefsRead{}, false
	}
	return refsRead(results, refs), true
}

func refsRead(results []sourceResult, refs []Ref) RefsRead {
	read := RefsRead{Rows: rowsByRef(results, refs), Complete: map[Tool]bool{}, Listed: map[Ref]bool{}}
	partial := map[Tool]bool{}
	for _, result := range results {
		if result.partial {
			partial[result.source.Tool] = true
		}
	}
	for _, result := range results {
		for _, inv := range result.inventories {
			read.Complete[inv.tool] = !partial[inv.tool]
			for _, ref := range refs {
				if _, listed := inv.files[ref.ID]; listed && ref.Tool == inv.tool {
					read.Listed[ref] = true
				}
			}
		}
	}
	return read
}

func rowsByRef(results []sourceResult, refs []Ref) map[Ref]Conversation {
	want := make(map[Ref]struct{}, len(refs))
	for _, ref := range refs {
		want[ref] = struct{}{}
	}
	found := make(map[Ref]Conversation, len(want))
	for _, result := range results {
		for _, row := range result.conversations {
			ref := Ref{Tool: row.Tool, ID: row.ID}
			if _, ok := want[ref]; ok {
				found[ref] = row
				delete(want, ref)
				if len(want) == 0 {
					return found
				}
			}
		}
	}
	return found
}

func (s *Scanner) find(ctx context.Context, tool Tool, id string, opts ScanOptions, opening bool) (Conversation, bool) {
	s.lock()
	defer s.unlock()
	results, _ := s.readAll(ctx, opts)
	return rowIn(results, tool, id, opening)
}

// busyReuseSpan is how old the last read may be for an open to use it
// while another read runs. A read begins when a file changed or a new
// freshSpan began, so the one before it is at most a span old, and the
// running one may itself take most of a span when a store or a cloud is
// slow to answer.
const busyReuseSpan = 2 * freshSpan

// findToOpen finds the conversation an open names. With no read
// running it reads afresh, as Find does. While one runs it takes the
// row from the read before it, which is the list the person clicked in,
// so the open neither waits for that read nor reads everything again.
// Open checks again that a live session still runs before it switches
// to it. A row that would resume a session waits for the running read
// instead: the session may have started again since, and a resume would
// start a second copy of it. That read may have looked at the running
// processes before the open arrived, so the open takes its rows only
// from a read that began after it arrived, and otherwise reads afresh.
func (s *Scanner) findToOpen(ctx context.Context, tool Tool, id string, opts ScanOptions) (Conversation, bool) {
	if !s.mu.TryLock() {
		if results, ok := s.readSince(opts, busyReuseSpan); ok {
			if c, found := rowIn(results, tool, id, true); found && !s.wouldResume(c) {
				return c, true
			}
		}
		arrived := s.beganReads()
		s.mu.Lock()
		if results, ok := s.readBegunAfter(opts, arrived); ok {
			s.mu.Unlock()
			return rowIn(results, tool, id, true)
		}
	}
	s.held()
	defer s.unlock()
	results, _ := s.readAll(ctx, opts)
	return rowIn(results, tool, id, true)
}

// wouldResume reports whether opening c would resume its session in a
// new tab: its route says so, or the process that ran it has ended. A
// Claude Code session of the desktop app or an editor opens through a
// link, which resumes it there and names no process to check, so it
// always waits: the session may have moved to a terminal since. A T3
// Code link resumes nothing, so it never waits.
func (s *Scanner) wouldResume(c Conversation) bool {
	switch c.Open.Kind {
	case RouteTerminal:
		return true
	case RouteFocus:
		return c.process == nil || !s.Processes.Alive(c.process.PID, c.process.ProcStart)
	case RouteLink:
		return c.Tool == ToolClaude && (c.App == AppDesktop || c.App == AppIDE) && c.t3 == nil
	default:
		return false
	}
}

// rowIn finds one conversation in a read. With opening it also gives
// the rows only an open names: the cloud row a shared row took in,
// which opens its page, and the threads of the helpers a row in scope
// lists. The mark and rename requests never reach those.
func rowIn(results []sourceResult, tool Tool, id string, opening bool) (Conversation, bool) {
	for _, result := range results {
		for _, c := range result.conversations {
			if c.Tool == tool && c.ID == id {
				return c, true
			}
			if opening && c.Cloud != nil && c.Tool == tool && c.Cloud.ID == id {
				return *c.Cloud.row, true
			}
		}
	}
	if !opening || !listsHelper(results, tool, id) {
		return Conversation{}, false
	}
	for _, result := range results {
		for _, c := range result.unlisted {
			if c.Tool == tool && c.ID == id {
				return c, true
			}
		}
	}
	return Conversation{}, false
}

// keptRead is the scanner's latest read of every store.
type keptRead struct {
	at time.Time
	// number is the read's place in readsBegun.
	number uint64
	// shape is the part of the options the rows depend on.
	shape   string
	results []sourceResult
}

// shapeOf is the part of the options a reader's rows depend on.
func shapeOf(opts ScanOptions) string {
	return opts.Editor + "\x00" + strings.Join(opts.Within, "\x00") + "\x00" + opts.shellAfter().String()
}

// beginRead counts a read that begins and returns its number.
func (s *Scanner) beginRead() uint64 {
	s.lastReadMu.Lock()
	defer s.lastReadMu.Unlock()
	s.readsBegun++
	return s.readsBegun
}

// beganReads is how many reads have begun.
func (s *Scanner) beganReads() uint64 {
	s.lastReadMu.Lock()
	defer s.lastReadMu.Unlock()
	return s.readsBegun
}

// keepRead remembers a finished read for readSince.
func (s *Scanner) keepRead(number uint64, opts ScanOptions, results []sourceResult) {
	kept := make([]sourceResult, len(results))
	for i, result := range results {
		kept[i] = copyOf(result)
		// A later scan places the kept Codex helpers again, in place.
		kept[i].unlisted = slices.Clone(result.unlisted)
	}
	s.lastReadMu.Lock()
	defer s.lastReadMu.Unlock()
	s.lastRead = keptRead{at: s.Now(), number: number, shape: shapeOf(opts), results: kept}
}

// readBegunAfter returns the rows of the latest read when it used the
// same options and began after the given count of reads had begun.
func (s *Scanner) readBegunAfter(opts ScanOptions, reads uint64) ([]sourceResult, bool) {
	s.lastReadMu.Lock()
	defer s.lastReadMu.Unlock()
	last := s.lastRead
	if last.results == nil || last.shape != shapeOf(opts) || last.number <= reads {
		return nil, false
	}
	return last.results, true
}

// readSince returns the rows of the latest read when it used the same
// options and ended no longer than span ago.
func (s *Scanner) readSince(opts ScanOptions, span time.Duration) ([]sourceResult, bool) {
	s.lastReadMu.Lock()
	defer s.lastReadMu.Unlock()
	last := s.lastRead
	if last.results == nil || last.shape != shapeOf(opts) || s.Now().Sub(last.at) > span {
		return nil, false
	}
	return last.results, true
}

// readAll reads every store. A tool's cloud conversations count among
// its own; cloudNote says why they are missing, when they are.
func (s *Scanner) readAll(ctx context.Context, opts ScanOptions) (results []sourceResult, cloudNote string) {
	readTable := sync.OnceValues(s.Processes.Table)
	number := s.beginRead()
	at := s.Now()
	claude, processErr := s.scanClaude(ctx, opts)
	claude = readAt(at, claude)
	if processErr == nil {
		moveTerminalT3Sessions(claude.conversations, readTable, s.Processes.Args)
		showStoppableSessions(claude.conversations, readTable)
	}
	claudeCloud, claudeNote := s.cloudRows(ctx, opts, ToolClaude, s.Cloud)
	claude.conversations = shareCloud(append(claude.conversations, claudeCloud...))
	whole := ctx.Err() == nil && len(opts.Within) == 0 && claude.source.Found && s.cloudWhole(ToolClaude, s.Cloud)
	claude.conversations = s.followTwins(claude.conversations, whole)
	s.sharedClouds = nil
	for _, c := range claude.conversations {
		if c.Cloud != nil {
			if s.sharedClouds == nil {
				s.sharedClouds = map[string]string{}
			}
			s.sharedClouds[markKey(c.Tool, c.ID)] = c.Cloud.ID
		}
	}
	appAt := s.Now()
	app := s.claudeAppRows(opts)
	if len(app.rows) > 0 {
		claude.source.Found = true
	}
	claude.conversations = append(claude.conversations, readAt(appAt, sourceResult{conversations: app.rows}).conversations...)
	claude.source.Note = joinNotes(claude.source.Note, app.note)
	if app.sidebarRead {
		claude.history = append(claude.history, historyRead{source: historyClaudeChat, at: appAt})
	}
	if app.coworkLocalRead {
		claude.history = append(claude.history, historyRead{source: historyClaudeCoworkLocal, at: appAt})
	}
	if app.coworkRemoteRead {
		claude.history = append(claude.history, historyRead{source: historyClaudeCoworkRemote, at: appAt})
	}
	codex := s.kept(ctx, ToolCodex, opts, s.codexFiles(), func() sourceResult { return s.scanCodex(ctx, opts) })
	codexCloud, codexNote := s.cloudRows(ctx, opts, ToolCodex, s.CodexCloud)
	codex.conversations = append(codex.conversations, codexCloud...)
	var notes []string
	for _, note := range []string{claudeNote, codexNote} {
		if note != "" {
			notes = append(notes, note)
		}
	}
	results = []sourceResult{
		claude,
		codex,
		s.kept(ctx, ToolCursor, opts, s.cursorFiles(), func() sourceResult {
			return s.cursor.scan(ctx, &s.Stores, s.SQLite, s.Processes, s.fillCursor, opts)
		}),
	}
	if s.hasChatGPTApp() {
		results = append(results, s.kept(ctx, ToolChatGPT, opts, s.chatGPTFiles(), func() sourceResult { return s.scanChatGPT(ctx, opts) }))
	}
	attachRuns(results)
	if opts.CPU {
		s.attachPaneCPU(results[0].conversations, readTable)
	}
	s.showStuckShells(results[0].conversations, opts.shellAfter(), readTable)
	s.placeLive(results, readTable)
	s.followAppArchives(results)
	// A canceled read stopped early, so its rows have gaps.
	if ctx.Err() == nil {
		s.keepRead(number, opts, results)
	}
	return results, strings.Join(notes, " ")
}

// joinNotes puts two notes about one source together, leaving out an
// empty one.
func joinNotes(first, second string) string {
	switch {
	case first == "":
		return second
	case second == "":
		return first
	default:
		return first + " " + second
	}
}

// weekPage picks one page from all: below to, from a week earlier, or
// from a week before the newest conversation when that week is empty.
// The first page also holds every open conversation, every one that
// needs the person or is named in needsYou, and pinned families of any
// age. It takes rows dated after to, which a skewed clock can write.
func weekPage(all []Conversation, to time.Time, first bool, needsYou map[Ref]bool) (page []Conversation, from time.Time, more bool) {
	var older []Conversation
	var newest time.Time
	pinned := pinnedFamilies(all)
	for _, c := range all {
		ref := Ref{Tool: c.Tool, ID: c.ID}
		onFirst := c.Live || needsPerson(c.State) || needsYou[ref] || pinned[ref]
		switch {
		case onFirst && first:
			page = append(page, c)
		case onFirst:
			// The first page already showed it.
		default:
			written := lastWritten(c)
			if !first && !written.Before(to) {
				continue
			}
			if len(older) == 0 || written.After(newest) {
				newest = written
			}
			older = append(older, c)
		}
	}
	from = to.Add(-pageSpan)
	if len(older) > 0 && newest.Before(from) {
		from = newest.Add(-pageSpan)
	}
	for _, c := range older {
		if lastWritten(c).Before(from) {
			more = true
		} else {
			page = append(page, c)
		}
	}
	return page, from, more
}

func pinnedFamilies(all []Conversation) map[Ref]bool {
	var queue []Ref
	for _, c := range all {
		if c.PinnedAt != "" {
			queue = append(queue, Ref{Tool: c.Tool, ID: c.ID})
		}
	}
	if len(queue) == 0 {
		return nil
	}
	children := map[Ref][]Ref{}
	for _, c := range all {
		if c.Parent != nil {
			children[*c.Parent] = append(children[*c.Parent], Ref{Tool: c.Tool, ID: c.ID})
		}
	}
	pinned := make(map[Ref]bool, len(queue))
	for i := 0; i < len(queue); i++ {
		ref := queue[i]
		if !pinned[ref] {
			pinned[ref] = true
			queue = append(queue, children[ref]...)
		}
	}
	return pinned
}

func lastWritten(c Conversation) time.Time {
	written, err := time.Parse(time.RFC3339, c.UpdatedAt)
	if err != nil {
		return time.Time{}
	}
	return written
}

// sourceResult is one reader's conversations, narrowed to the scan's folders.
type sourceResult struct {
	source        Source
	conversations []Conversation
	history       []historyRead
	// runs are the running Codex exec runs, listed under the session that started them.
	runs []codexExecRun
	// unlisted are threads that are no row but open from a row's helpers:
	// running Codex exec runs and working Codex native subagents.
	unlisted []Conversation
	// inventories are the sources this read listed completely.
	inventories []inventory
	// partial says a store of the tool was not listed completely, though
	// others were: a session missing from inventories may be in it.
	partial bool
}

func missing(tool Tool, note string) sourceResult {
	return sourceResult{source: Source{Tool: tool, Label: tool.Label(), Note: note}}
}

// needsSQLite is the result for a store only the sqlite3 command reads.
func needsSQLite(tool Tool, note string) sourceResult {
	result := missing(tool, note)
	result.source.Needs = "sqlite3"
	return result
}

func found(tool Tool, conversations []Conversation) sourceResult {
	return sourceResult{source: Source{Tool: tool, Label: tool.Label(), Found: true}, conversations: conversations}
}

func sortNewestFirst(list []Conversation) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].UpdatedAt > list[j].UpdatedAt })
}

func within(list []Conversation, roots []string) []Conversation {
	if len(roots) == 0 {
		return list
	}
	var kept []Conversation
	for _, c := range list {
		if inAnyRoot(c.Folder, roots) {
			kept = append(kept, c)
		}
	}
	return kept
}

func inAnyRoot(folder string, roots []string) bool {
	if folder == "" {
		return false
	}
	for _, root := range roots {
		if _, ok := filealias.PathBelow(root, folder); ok {
			return true
		}
	}
	return false
}

func timeFromMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// editorApp is an editor whose URL scheme opens extension links.
type editorApp struct {
	// id is the editor id the Settings page uses, and its URL scheme.
	id, label string
	// app is the macOS application name, for opening a folder in it.
	app string
	// extensions is the folder under home that holds its extensions.
	extensions string
}

var editorApps = []editorApp{
	{"cursor", "Cursor", "Cursor", ".cursor/extensions"},
	{"vscode", "VS Code", "Visual Studio Code", ".vscode/extensions"},
	{"vscode-insiders", "VS Code Insiders", "Visual Studio Code - Insiders", ".vscode-insiders/extensions"},
	{"vscodium", "VSCodium", "VSCodium", ".vscode-oss/extensions"},
}

// extensionEditor picks the editor that opens an extension's link: the
// one chosen in Settings when the extension is installed there,
// otherwise the first editor that has it, otherwise the chosen one.
func extensionEditor(home, extension, chosen string) editorApp {
	installed := func(dir string) bool {
		matches, _ := filepath.Glob(filepath.Join(home, dir, extension+"-*"))
		return len(matches) > 0
	}
	for _, app := range editorApps {
		if app.id == chosen && installed(app.extensions) {
			return app
		}
	}
	for _, app := range editorApps {
		if installed(app.extensions) {
			return app
		}
	}
	for _, app := range editorApps {
		if app.id == chosen {
			return app
		}
	}
	return editorApps[0]
}

// shellQuote quotes a path for a POSIX shell.
func shellQuote(path string) string {
	return shellquote.POSIX(path)
}

// resumeIn runs command in folder, or as is when the folder is unknown.
// A folder that cannot safely be typed into the terminal gives no line.
func resumeIn(folder, command string) string {
	return resumeLine(shellSystem, folder, command)
}

// shellSystem picks the shell a resume line is written for. Tests pin
// it, so the lines they expect do not depend on the system they run on.
var shellSystem = runtime.GOOS

// resumeLine is the line that runs command in folder, for the shell a
// person on goos types in: PowerShell on Windows, a POSIX shell elsewhere.
func resumeLine(goos, folder, command string) string {
	if ambiguousTerminalPath(goos, folder) {
		return ""
	}
	return terminal.CommandHere(goos, posixResumeLine(folder, command))
}

func posixResumeLine(folder, command string) string {
	if hasControl(folder) {
		return ""
	}
	if folder == "" {
		return command
	}
	return "cd " + shellQuote(folder) + " && " + command
}
