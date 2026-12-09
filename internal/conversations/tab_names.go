package conversations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

// tabNameReadPause keeps a failed read from running on every refresh.
const tabNameReadPause = 5 * time.Minute

// tabChat is a live chat whose tab name a sync may follow, as the last
// scan found it.
type tabChat struct {
	c    Conversation
	host terminalHost
}

// tabChats is what the last scan found for SyncTabNames.
type tabChats struct {
	opts  ScanOptions
	chats []tabChat
}

func uniqueTabChats(results []sourceResult) []tabChat {
	var chats []tabChat
	onTTY := map[string]int{}
	for _, result := range results {
		for index, rows := range [][]Conversation{result.conversations, result.unlisted} {
			for _, c := range rows {
				if c.Open.Kind != RouteFocus || c.placed == nil {
					continue
				}
				if len(c.placed.ttys) > 0 {
					for _, tty := range c.placed.ttys {
						onTTY[tty]++
					}
					continue
				}
				if c.placed.host.TTY != "" {
					onTTY[c.placed.host.TTY]++
				}
				host, ok := tabOf(c)
				if index == 0 && ok && !RenameReachesCloud(c) && terminal.CanReadTabNames(host.App, runtime.GOOS) {
					chats = append(chats, tabChat{c: c, host: host})
				}
			}
		}
	}
	return slices.DeleteFunc(chats, func(chat tabChat) bool { return onTTY[chat.host.TTY] != 1 })
}

func (s *Scanner) keepTabChats(opts ScanOptions, results []sourceResult) {
	var chats []tabChat
	// A folder-limited scan cannot count chats outside its scope that share a tty.
	if len(opts.Within) == 0 {
		chats = uniqueTabChats(results)
	}
	opts.Before, opts.Query, opts.Tool, opts.NeedsYou = time.Time{}, "", "", nil
	s.tabChatsMu.Lock()
	defer s.tabChatsMu.Unlock()
	s.tabChats = tabChats{opts: opts, chats: chats}
}

// TabRenameFailure is a tab name a sync did not give its chat.
type TabRenameFailure struct {
	Conversation Conversation
	Err          error
}

// SyncTabNames gives each live chat the name the person typed on its
// tab since the server last looked, through the path a rename from the
// list takes. It looks at each app's tabs once, and only at apps that
// show a chat of the last scan. Only a tab with one pane counts, and
// only a name typed since the last look: a name the server wrote
// itself equals the saved one, and an older name never replaces a
// newer one. A sync already running makes this one do nothing.
func (s *Scanner) SyncTabNames(ctx context.Context, launcher Launcher, inTool RenameInTool) []TabRenameFailure {
	if !s.tabSyncMu.TryLock() {
		return nil
	}
	defer s.tabSyncMu.Unlock()
	s.tabChatsMu.Lock()
	kept := s.tabChats
	s.tabChatsMu.Unlock()
	if len(kept.chats) == 0 {
		return nil
	}
	// Take the saved names before checking for a rename and reading the tabs.
	marks, _, err := readMarks(s.MarksPath, s.Now())
	if err != nil {
		return nil
	}
	byApp := map[string][]tabChat{}
	for _, chat := range kept.chats {
		if s.Now().Before(s.tabReadsPaused[chat.host.App]) {
			continue
		}
		release, err := s.LockRename(chat.c.Tool, chat.c.ID)
		if err != nil {
			continue
		}
		release()
		byApp[chat.host.App] = append(byApp[chat.host.App], chat)
	}
	var failures []TabRenameFailure
	for _, app := range slices.Sorted(maps.Keys(byApp)) {
		readCtx, cancel := context.WithTimeout(ctx, terminal.TabNameReadTimeout)
		tabs, err := launcher.ReadTabNames(readCtx, app)
		cancel()
		if err != nil {
			if s.tabReadsPaused == nil {
				s.tabReadsPaused = map[string]time.Time{}
			}
			s.tabReadsPaused[app] = s.Now().Add(tabNameReadPause)
			continue
		}
		byTTY := map[string]TerminalTab{}
		shown := map[string]int{}
		for _, tab := range tabs {
			for _, tty := range tab.TTYs {
				byTTY[tty] = tab
				shown[tty]++
			}
		}
		for _, chat := range byApp[app] {
			tab, ok := byTTY[chat.host.TTY]
			if !ok || shown[chat.host.TTY] != 1 || len(tab.TTYs) != 1 {
				continue
			}
			if err := s.followTabName(ctx, kept.opts, marks, chat, tab.Name, inTool); err != nil {
				failures = append(failures, TabRenameFailure{Conversation: chat.c, Err: err})
			}
		}
	}
	return failures
}

// errTabMoved says the chat no longer runs alone in the tab it was
// read from.
var errTabMoved = errors.New("the chat left the tab")

// followTabName renames chat after name when the person typed it on
// the tab since the last look. The look is recorded first, whatever
// follows, so a name is tried once per change.
func (s *Scanner) followTabName(ctx context.Context, opts ScanOptions, file marksFile, chat tabChat, name string, inTool RenameInTool) error {
	release, err := s.LockRename(chat.c.Tool, chat.c.ID)
	if errors.Is(err, ErrRenameInProgress) {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	saved := file.Marks[markKey(chat.c.Tool, chat.c.ID)].Title
	changed, first, sameTab := s.noteTabName(chat, name, saved)
	if !changed || name == "" {
		return nil
	}
	if name == saved || (first && saved != "") {
		return nil
	}
	// A tab keeps the name of an earlier chat it ran, and macOS reuses
	// ttys, so a first look at that name is not one the person typed.
	if first && slices.ContainsFunc(sameTab, func(key string) bool { return file.Marks[key].Title == name }) {
		return nil
	}
	title, err := CleanTitle(name)
	if err != nil {
		return err
	}
	if title == saved || !stillRuns(chat.c, s.Processes) {
		return nil
	}
	_, err = s.renameChat(ctx, ChatRename{
		Tool: chat.c.Tool, ID: chat.c.ID, Title: title, Opts: opts, InTool: inTool,
		tab: &chat,
	})
	if errors.Is(err, errTabMoved) {
		return nil
	}
	return err
}

func tabSessionOf(c Conversation) string {
	session := strconv.Itoa(c.process.PID) + "@" + c.process.ProcStart
	// A Codex thread can outlive the terminal client that showed it.
	if client := c.placed.process; client != *c.process {
		session += "|" + strconv.Itoa(client.PID) + "@" + client.ProcStart
	}
	return session
}

func (s *Scanner) resetTabNameObservation(c Conversation, host terminalHost) {
	path := s.tabsPath()
	release, err := lockMarks(path)
	if err != nil {
		return
	}
	defer release()
	file := readTabs(path)
	key := markKey(c.Tool, c.ID)
	tab, ok := file.Tabs[key]
	if !ok || tab.Host != host || tab.NameSession != tabSessionOf(c) || tab.NameFingerprint == "" {
		return
	}
	tab.NameSession = ""
	file.Tabs[key] = tab
	_ = writeJSONFile(path, file)
}

// noteTabName records an observation only if the chat's saved title still
// matches the snapshot taken before reading the terminal.
func (s *Scanner) noteTabName(chat tabChat, name, saved string) (changed, first bool, sameTab []string) {
	key, host, session := markKey(chat.c.Tool, chat.c.ID), chat.host, tabSessionOf(chat.c)
	path := s.tabsPath()
	if path == "" {
		return false, false, nil
	}
	release, err := lockMarks(path)
	if err != nil {
		return false, false, nil
	}
	defer release()
	file := readTabs(path)
	tab, ok := file.Tabs[key]
	if !ok || tab.Host != host {
		tab = rememberedTab{Host: host, At: stamp(s.Now())}
	}
	if tab.NameSession != session {
		tab.NameFingerprint, tab.NameSession = "", session
	}
	hash := sha256.Sum256([]byte(name))
	fingerprint := hex.EncodeToString(hash[:])
	if tab.NameFingerprint == fingerprint {
		return false, false, nil
	}
	current, err := s.savedName(chat.c.Tool, chat.c.ID)
	if err != nil || current != saved {
		return false, false, nil
	}
	first = tab.NameFingerprint == ""
	inherited := false
	for other, kept := range file.Tabs {
		if other == key || kept.Host != host {
			continue
		}
		sameTab = append(sameTab, other)
		inherited = inherited || kept.NameFingerprint == fingerprint
	}
	tab.NameFingerprint = fingerprint
	file.Tabs[key] = tab
	if writeJSONFile(path, file) != nil {
		return false, false, nil
	}
	if first && inherited {
		return false, true, nil
	}
	return true, first, sameTab
}
