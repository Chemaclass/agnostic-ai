package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

type Launcher = terminal.Launcher

type TerminalTab = terminal.TerminalTab

var (
	errNotHere             = terminal.ErrNotHere
	errAutomationDenied    = terminal.ErrAutomationDenied
	errSystemEventsDenied  = terminal.ErrSystemEventsDenied
	errAccessibilityDenied = terminal.ErrAccessibilityDenied
	errPasteDropped        = terminal.ErrPasteDropped
	errNotInFront          = terminal.ErrNotInFront
)

// errControlCharacters means a command holds a character a terminal
// acts on as it is typed: single quotes stop the shell, not the terminal, so a
// carriage return or escape in a folder name would run what follows.
var errControlCharacters = errors.New("holds control characters")

// hasControl reports whether text holds a control character, C0, DEL
// or C1 (some terminals read U+009B as CSI), or is not valid UTF-8,
// which a terminal may decode as one.
func hasControl(text string) bool {
	if !utf8.ValidString(text) {
		return true
	}
	return strings.IndexFunc(text, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }) >= 0
}

// Unix terminal profiles can use shells with different single-quote escapes.
func ambiguousTerminalPath(goos, path string) bool {
	return goos != "windows" && strings.Contains(path, `\'`)
}

const ambiguousTerminalPathReason = "contains a backslash followed by a single quote, which some shells read differently"
const ambiguousTerminalFolder = "Cannot open the session in a new terminal because its folder name " + ambiguousTerminalPathReason + "."

// editorUserDirs maps an editor app to its folder under Application
// Support, whose globalStorage/storage.json records the open windows.
var editorUserDirs = map[string]string{
	"Cursor":                        "Cursor",
	"Visual Studio Code":            "Code",
	"Visual Studio Code - Insiders": "Code - Insiders",
	"VSCodium":                      "VSCodium",
}

// openWindowFolders lists the folders of the windows the editor state at
// storagePath records, as folderKey values. The editor saves it as windows
// change, so a window opened moments ago may not be listed yet.
func openWindowFolders(storagePath string) map[string]bool {
	folders := map[string]bool{}
	data, err := os.ReadFile(storagePath)
	if err != nil {
		return folders
	}
	var state struct {
		WindowsState struct {
			OpenedWindows []struct {
				Folder string `json:"folder"`
			} `json:"openedWindows"`
			LastActiveWindow struct {
				Folder string `json:"folder"`
			} `json:"lastActiveWindow"`
		} `json:"windowsState"`
	}
	if json.Unmarshal(data, &state) != nil {
		return folders
	}
	for _, window := range append(state.WindowsState.OpenedWindows, state.WindowsState.LastActiveWindow) {
		// The editor percent-encodes every character but letters, digits,
		// "-._~" and "/", so @scope is written %40scope.
		if u, err := url.Parse(window.Folder); err == nil && u.Scheme == "file" {
			folders[windowPath(u.Path)] = true
		}
	}
	return folders
}

// folderKey is the form a folder takes in openWindowFolders.
func folderKey(folder string) string {
	return windowPath(uriPath(filepath.ToSlash(folder)))
}

// windowPath drops a trailing slash and writes a Windows drive in lower
// case, as the editor does: /c:/Users.
func windowPath(path string) string {
	path = strings.TrimSuffix(path, "/")
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = "/" + strings.ToLower(path[1:2]) + path[2:]
	}
	return path
}

// enclosingWindowFolder returns the nearest folder, folder itself or
// one above it, that the editor state at storagePath lists a window on.
// Opening that folder brings its window forward; opening a subfolder of
// it would open a new window. A window on home or the root holds no
// project, so the search stops below them.
func enclosingWindowFolder(storagePath, folder, home string) (string, bool) {
	windows := openWindowFolders(storagePath)
	dir := filepath.Clean(folder)
	if windows[folderKey(dir)] {
		return dir, true
	}
	for {
		parent := filepath.Dir(dir)
		if parent == dir || parent == filepath.Dir(parent) || parent == filepath.Clean(home) {
			return "", false
		}
		if windows[folderKey(parent)] {
			return parent, true
		}
		dir = parent
	}
}

// Open reopens a conversation along its route. The conversation comes
// from the server's own scan, never from the request.
func Open(ctx context.Context, c Conversation, processes Processes, launcher Launcher) OpenReply {
	reply := openRoute(ctx, c, processes, launcher)
	reply.Command = terminal.CommandHere(shellSystem, reply.Command)
	return reply
}

func openRoute(ctx context.Context, c Conversation, processes Processes, launcher Launcher) OpenReply {
	if c.App == AppCloud || c.Tool == ToolChatGPT {
		return openCloud(ctx, c, launcher)
	}
	if c.t3 != nil {
		return openT3(ctx, c, processes, launcher)
	}
	if ambiguousTerminalPath(shellSystem, c.Folder) {
		c.Open.Command = ""
	}
	switch c.Open.Kind {
	case RouteLink:
		return openLink(ctx, c, launcher)
	case RouteFocus:
		return focusTerminal(ctx, c, processes, launcher)
	case RouteTerminal:
		held, ok := heldNow(c, processes)
		if ok {
			return focusTerminal(ctx, held, processes, launcher)
		}
		if livenessUnknown(held) {
			return OpenReply{Message: livenessUnknownMessage, Command: c.Open.Command}
		}
		return resumeTerminal(ctx, c, launcher)
	default:
		return OpenReply{Message: fmt.Sprintf("No way to open a %s conversation here.", c.Tool.Label())}
	}
}

// livenessUnknownMessage says why a terminal session whose process could
// not be checked is not resumed: a second client would compete with a
// running one.
const livenessUnknownMessage = "Could not check whether this session still runs, so it is not resumed from here. If it has ended, run this command in a terminal."

// livenessUnknown: the scan could not tell whether a process still
// holds this terminal session.
func livenessUnknown(c Conversation) bool {
	return c.liveUnknown && !c.Live && c.Open.Command != ""
}

// subagentFinished is the reply for a subagent its chat no longer
// lists, once the chat opened: it finished, or it was never there.
const subagentFinished = "That subagent has finished. Its chat is open."

// paneTarget is the helper whose pane an open of subagent brings
// forward: the subagent itself, or the nearest helper it runs inside,
// when one has a terminal pane of its own.
func paneTarget(helpers []helper, subagent string) (helper, bool) {
	picked, listed := subagentIn(helpers, subagent)
	if subagent == "" || !listed {
		return helper{}, false
	}
	for _, h := range append([]helper{picked}, ancestorsOf(helpers, picked)...) {
		if h.Reach == reachPane && h.member != "" {
			return h, true
		}
	}
	return helper{}, false
}

// subagentReply adds which subagent was asked for to the reply of what
// opened: its own pane, the pane of a helper it runs inside, or the chat
// it runs in. Only its own pane needs no note. Otherwise the note says
// how to reach it from there: the agent rows below the prompt, the row
// of each helper it runs inside, or the command that shows its pane.
// Only a terminal tab shows the rows; the tool takes no command that
// shows a subagent, and nothing is typed into the tab.
func subagentReply(reply OpenReply, c Conversation, picked helper, pane, attach string) OpenReply {
	reply.Helper = &picked
	if pane == picked.ID {
		reply.Reached = reachedSubagent
		return reply
	}
	reply.Reached = reachedParent
	// The helpers it runs inside, nearest first, up to the one whose
	// pane came to the front.
	var inside []helper
	for _, h := range ancestorsOf(c.Helpers, picked) {
		if h.ID == pane {
			break
		}
		inside = append(inside, h)
	}
	name := picked.shownName()
	rows := pane != "" || (c.App == AppCLI && c.Open.Kind == RouteFocus && (c.placed == nil || !c.placed.claudeBackground))
	switch {
	case attach != "":
		owner := picked
		if target, ok := paneTarget(c.Helpers, picked.ID); ok {
			owner = target
		}
		reply.Message += fmt.Sprintf(" The pane of '%s' is in a tmux session no terminal shows. Run this command to see it.", owner.shownName())
		reply.Command = attach
	case !rows && name != "":
		reply.Message += fmt.Sprintf(" Its subagent is '%s'.", name)
	case !rows:
	case len(inside) > 0 || (pane == "" && picked.Reach == reachNested && picked.ParentName != ""):
		reply.Message += nestedNote(picked, inside)
	case name != "":
		reply.Message += fmt.Sprintf(" Press the down arrow to pick '%s' below the prompt, then Enter.", name)
	default:
		reply.Message += " Press the down arrow to pick its subagent below the prompt, then Enter."
	}
	return reply
}

// nestedNote says which helpers to open, outermost first, to reach a
// subagent that runs inside others; inside lists them nearest first.
func nestedNote(picked helper, inside []helper) string {
	if len(inside) == 0 {
		return fmt.Sprintf(" It runs inside '%s'. Open that row first.", picked.ParentName)
	}
	parent := inside[0].shownName()
	if len(inside) == 1 {
		return fmt.Sprintf(" It runs inside '%s'. Open that row first.", parent)
	}
	path := make([]string, 0, len(inside))
	for _, h := range slices.Backward(inside) {
		path = append(path, "'"+h.shownName()+"'")
	}
	return fmt.Sprintf(" It runs inside '%s'. Open %s.", parent, strings.Join(path, ", then "))
}

// heldNow checks a cursor-agent chat's store again before it is resumed:
// the chat may have started after the scan, or be older than the scan
// checks, and a resume would start a second copy of it.
func heldNow(c Conversation, processes Processes) (Conversation, bool) {
	if c.Tool != ToolCursor || c.store == "" {
		return c, false
	}
	// This fresh read alone decides whether the chat may still run.
	held, err := processes.Holders([]string{c.store})
	pid := held[c.store]
	if pid <= 0 {
		c.liveUnknown = err != nil
		return c, false
	}
	// Another program with the store open, such as a database viewer,
	// must not stop an ended chat from resuming; a holder whose command
	// cannot be read may be the chat itself.
	if command := processes.Args([]int{pid})[pid]; !agentCommands[commandName(command)] {
		c.liveUnknown = err != nil || command == ""
		return c, false
	}
	c.Live = true
	c.process = &liveProcess{PID: pid}
	c.Open.Kind = RouteFocus
	if table, err := processes.Table(); err == nil {
		place(&c, nil, table, processes.Args)
	}
	return c, true
}

// openLink hands the conversation to its app. An editor extension
// opens a link in the frontmost window of the editor, so the folder the
// conversation ran in opens first; when it cannot, the link still goes,
// and may land in another window.
func openLink(ctx context.Context, c Conversation, launcher Launcher) OpenReply {
	app := strings.TrimPrefix(c.Open.Label, "Open in ")
	var folderErr error
	if c.editor != nil && c.Folder != "" {
		folderErr = launcher.OpenFolder(ctx, c.editor.app, c.Folder)
	}
	if err := launcher.OpenLink(ctx, c.Open.Link); err != nil {
		return OpenReply{Message: fmt.Sprintf("Could not hand the conversation to %s. Open this link instead: %s", app, c.Open.Link)}
	}
	if errors.Is(folderErr, errNotHere) {
		return OpenReply{Opened: true, Message: fmt.Sprintf("Opened in %s. On this system agnostic-ai cannot open its folder first, so it may show in another window.", app)}
	}
	if folderErr != nil {
		return OpenReply{Opened: true, Message: fmt.Sprintf("Opened in %s, but its folder %s could not be opened, so it may show in another window.", app, c.Folder)}
	}
	return OpenReply{Opened: true, Message: fmt.Sprintf("Opened in %s.", app)}
}

// cloudOpening is what opening a tool's cloud conversation says.
type cloudOpening struct {
	// opened is the reply when the link opened.
	opened string
	// failed starts the reply when it did not; the link follows.
	failed string
	// home is where the person finds the conversation by hand.
	home string
}

var cloudOpenings = map[Tool]cloudOpening{
	ToolClaude:  {opened: "Opened on claude.ai.", failed: "Could not open a browser. This session runs in the cloud: open ", home: claudeCloudLink},
	ToolCodex:   {opened: "Opened in the Codex app.", failed: "Could not open the Codex app. This thread runs in the cloud: open ", home: "the Codex app"},
	ToolChatGPT: {opened: "Opened on chatgpt.com.", failed: "Could not open a browser. Open ", home: "chatgpt.com"},
}

// openCloud opens a cloud conversation where its tool shows it: a
// Claude Code session's own page in the browser, a Codex thread in the
// Codex app.
func openCloud(ctx context.Context, c Conversation, launcher Launcher) OpenReply {
	opening := cloudOpenings[c.Tool]
	if err := checkedLink(c.Open.Link); err != nil {
		return OpenReply{Message: "This conversation runs in the cloud and its link is not one this version opens. Find it in " + opening.home + " by its title."}
	}
	if err := launcher.OpenLink(ctx, c.Open.Link); err != nil {
		return OpenReply{Message: opening.failed + c.Open.Link}
	}
	return OpenReply{Opened: true, Message: opening.opened}
}

func allowControl(blocked, app, then string) string {
	return fmt.Sprintf("macOS blocked %s. Allow Agnostic Companion, or the terminal that runs agnostic-ai serve, to control %s in System Settings › Privacy & Security › Automation, %s.", blocked, app, then)
}

// resumeTerminal resumes an ended session in a new tab of the app it
// last ran in. Its old tab is never typed into: a shell waiting in a
// builtin such as read looks the same as one at its prompt.
func resumeTerminal(ctx context.Context, c Conversation, launcher Launcher) OpenReply {
	if ambiguousTerminalPath(shellSystem, c.Folder) {
		return OpenReply{Message: ambiguousTerminalFolder}
	}
	app := ""
	if c.lastTab != nil {
		app = c.lastTab.App
	}
	controlled := OpenReply{Message: "Its folder name holds control characters, which a terminal would act on as they are typed, so it is not resumed from here."}
	if c.Open.Command == "" && unsafeConfigFolder(c) {
		return OpenReply{Message: unsafeConfigFolderMessage}
	}
	if c.Open.Command == "" && c.Folder == "" {
		return OpenReply{Message: "Its folder is not known, and it resumes only from the folder it started in, so it is not resumed from here."}
	}
	if c.Open.Command == "" {
		return controlled
	}
	opened := openInTab(ctx, launcher, app, c.Open.Command)
	switch {
	case opened.err == nil && opened.window:
		return OpenReply{Opened: true, Message: "Resumed in a new Terminal window."}
	case opened.err == nil:
		return OpenReply{Opened: true, Message: fmt.Sprintf("Resumed in a new %s tab.", opened.app)}
	case errors.Is(opened.err, errControlCharacters):
		return controlled
	default:
		return notOpenedInTab(opened, c.Open.Command)
	}
}

// notOpenedInTab says why openInTab could not run command, and offers
// it to run by hand.
func notOpenedInTab(opened tabOpening, command string) OpenReply {
	byHand := func(message string) OpenReply { return OpenReply{Message: message, Command: command} }
	refused, isRefused := errors.AsType[*terminal.RunRefused](opened.err)
	switch {
	case isRefused:
		return byHand(refused.Error() + " Run this command in a terminal.")
	case errors.Is(opened.err, errAutomationDenied):
		return byHand(allowControl("opening "+opened.app, opened.app, "or run this command yourself"))
	case opened.window && errors.Is(opened.err, errNotHere):
		return byHand("This system cannot open a terminal from the page. Run this command in a terminal.")
	case opened.window:
		return byHand("Could not open a Terminal window. Run this command in a terminal.")
	case errors.Is(opened.err, context.DeadlineExceeded):
		return byHand(waitingForPrompt(opened.app))
	case errors.Is(opened.err, terminal.ErrKonsoleCommandsOff):
		return byHand("Opened a new Konsole tab in its folder, but " + opened.err.Error() + ", or run this command there.")
	default:
		return byHand(fmt.Sprintf("Could not open a %s tab. Run this command in a terminal.", opened.app))
	}
}

func waitingForPrompt(app string) string {
	return fmt.Sprintf("macOS is waiting for you to allow control of %s. Answer its prompt, then click again.", app)
}

// tabOpening is where openInTab ran a command, or why it could not.
type tabOpening struct {
	// app got the command: the app asked for, or Terminal for a window.
	app string
	// window is true when it went to a new Terminal window.
	window bool
	err    error
}

// openInTab runs command in a new tab of app when app takes one, else
// in a new Terminal window. Terminal before macOS 26 has no do script
// in new tab, so a failed Terminal tab falls back to a window, as does a
// tab app whose command cannot reach it; a refused or unanswered
// permission does not, since the window needs it too.
func openInTab(ctx context.Context, launcher Launcher, app, command string) tabOpening {
	if hasControl(command) {
		return tabOpening{app: app, err: errControlCharacters}
	}
	if terminal.SupportsTabs(app) {
		err := launcher.RunInNewTab(ctx, app, command)
		fallsBack := app == "Terminal" || errors.Is(err, terminal.ErrNoTabCommand)
		_, refused := errors.AsType[*terminal.RunRefused](err)
		if err == nil || !fallsBack || errors.Is(err, errAutomationDenied) || errors.Is(err, context.DeadlineExceeded) || refused {
			return tabOpening{app: app, err: err}
		}
	}
	return tabOpening{app: "Terminal", window: true, err: launcher.RunInNewTerminal(ctx, command)}
}

// focusTerminal switches to the exact tab that runs a live session. It
// never starts a second copy, and never offers the resume command for
// one: that would compete with the running one.
// Only a selected tab counts as opened; an app brought forward with
// another tab in front says where the session is instead. A session
// that ended since the scan resumes as an ended one does.
func focusTerminal(ctx context.Context, c Conversation, processes Processes, launcher Launcher) OpenReply {
	if c.Tool == ToolCodex && c.process != nil && c.process.PID == 0 {
		return OpenReply{Message: "Several processes hold this Codex thread open. Switch to its terminal."}
	}
	if c.process == nil {
		return resumeTerminal(ctx, c, launcher)
	}
	alive, err := processes.AliveAmong([]ProcessRef{{PID: c.process.PID, ProcStart: c.process.ProcStart}})
	if err != nil {
		if ambiguousTerminalPath(shellSystem, c.Folder) {
			return OpenReply{Message: ambiguousTerminalFolder}
		}
		return OpenReply{Message: livenessUnknownMessage, Command: c.Open.Command}
	}
	if !alive[c.process.PID] {
		return resumeTerminal(ctx, c, launcher)
	}
	placed := c.placed
	// Windows places no process in a terminal, and no window comes forward.
	// Nor can it tell a thread Codex's background service keeps, which no
	// resume command may compete with.
	if placed == nil && shellSystem == "windows" {
		resume := c.Open.Command
		if c.Tool == ToolCodex {
			resume = ""
		}
		return resumeElsewhere(fmt.Sprintf("It is open in another window (process %d), and agnostic-ai cannot bring a window forward on Windows. Switch to it there.", c.process.PID), resume)
	}
	// A thread the Codex daemon holds is live even with no client in
	// front of it, so the reply never offers to resume it again.
	if c.Tool == ToolCodex && (placed == nil || len(placed.ttys) > 0) {
		switch {
		case placed == nil:
			return OpenReply{Message: fmt.Sprintf("Codex keeps this thread open in the background (process %d), but no Codex terminal shows it.", c.process.PID)}
		case len(placed.ttys) == 1:
			if !processes.Alive(placed.process.PID, placed.process.ProcStart) {
				return OpenReply{Message: "Could not confirm that the only matching Codex terminal is still open."}
			}
			reply := switchToHost(ctx, c.Folder, *placed, processes, launcher, "")
			reply.Guessed = reply.Opened
			return reply
		default:
			return OpenReply{Message: fmt.Sprintf("Codex keeps this thread open in the background and does not say which of its sessions shows it (%s). Switch to it there.", strings.Join(shortTTYs(placed.ttys), ", "))}
		}
	}
	if placed == nil {
		return resumeElsewhere(fmt.Sprintf("It is open (process %d), but the terminal that runs it could not be found, as in a detached tmux session or after its tab closed. Switch to it there.", c.process.PID), c.Open.Command)
	}
	if c.Tool == ToolCodex && !placed.clientStillRuns(c.process.PID, processes) {
		return OpenReply{Message: "Could not confirm that the Codex terminal still shows this thread."}
	}
	if placed.claudeBackground {
		return openClaudeBackground(ctx, c, processes, launcher)
	}
	resume := c.Open.Command
	// The daemon keeps holding the thread after its client ends, so a resume would compete with it.
	if c.Tool == ToolCodex && placed.process.PID != c.process.PID {
		resume = ""
	}
	return switchToHost(ctx, c.Folder, *placed, processes, launcher, resume)
}

// resumeElsewhere is the reply for a session a process holds where no
// tab can be shown. It offers the resume command, which never runs
// here: a second copy would compete with the first.
func resumeElsewhere(message, resume string) OpenReply {
	if resume == "" {
		return OpenReply{Message: message}
	}
	return OpenReply{Message: message + " To resume it elsewhere, end that process first, then run this command.", Command: resume}
}

// editorOpener is what opens a window of editor: for a JetBrains IDE the
// bundle that runs the terminal, whose list names the projects it has
// open, otherwise the editor. known is false for a JetBrains IDE with no
// window to choose: no absolute bundle path, or an IDE that has quit
// since the scan and left its list marking projects open.
func editorOpener(editor string, host terminalHost, processes Processes) (app string, known bool) {
	if !terminal.JetBrainsIDE(editor) {
		return editor, true
	}
	if !terminal.JetBrainsIDE(host.bundle) || !processes.Alive(host.ide, "") {
		return editor, false
	}
	return host.bundle, true
}

// tmuxClientFolder is the folder that names the window of a tmux client
// running in outer. A JetBrains IDE window is the project the client's
// own terminal runs in, whatever folder the pane shows; another editor
// keeps the pane's folder.
func tmuxClientFolder(outer terminalHost, client int, folder string, processes Processes) string {
	if editor, ok := terminal.EditorName(outer.App); ok && terminal.JetBrainsIDE(editor) {
		return processes.Cwds([]int{client})[client]
	}
	return folder
}

// switchToHost brings forward the terminal placed shows: the exact tab
// in a tab app, else the app, or the editor window open on folder.
// resume, when set, is offered when no tab shows the terminal.
func switchToHost(ctx context.Context, folder string, placed placement, processes Processes, launcher Launcher, resume string) OpenReply {
	switchThere := func(message string) OpenReply {
		return OpenReply{Message: message}
	}
	app, pid, tty := placed.host.App, placed.process.PID, terminal.ShortTTY(placed.host.TTY)
	if app == "tmux" {
		if client, err := launcher.ShowTmuxPane(ctx, placed.host.tmuxServer, placed.host.TTY); err == nil && client != 0 {
			if table, err := processes.Table(); err == nil {
				if outer, _ := hostOf(table, client); outer.TTY != "" && outer.App != "tmux" {
					placed.host = outer
					return switchToHost(ctx, tmuxClientFolder(outer, client, folder, processes), placed, processes, launcher, resume)
				}
			}
		}
		app = ""
	}
	where := "It runs"
	tab := "the " + app + " tab that runs it"
	var confirmation string
	if len(placed.ttys) == 1 {
		where = "The only matching terminal is"
		tab = "the only matching Codex tab in " + app
		confirmation = " The session could not be confirmed."
	}
	cannot := "its tab cannot be selected from outside"
	setupNeeded := false
	if terminal.SupportsTabs(app) {
		ok, err := launcher.FocusTab(ctx, app, placed.host.TTY)
		var setup terminal.TabSetupError
		switch {
		case errors.As(err, &setup):
			cannot, setupNeeded = setup.Error(), true
		case errors.Is(err, terminal.ErrNoTabCommand):
			// Without its command the app still comes forward below.
		case ok && errors.Is(err, errNotInFront):
			return switchThere("Selected " + tab + "." + confirmation + " Bring its window forward if needed.")
		case errors.Is(err, errAutomationDenied):
			return switchThere(allowControl("switching to "+app, app, "then click again"))
		case errors.Is(err, context.DeadlineExceeded):
			return switchThere(waitingForPrompt(app))
		case err != nil || !ok:
			return resumeElsewhere(fmt.Sprintf("%s in %s on %s (process %d), but no tab shows that terminal. Switch to it there.", where, app, tty, pid), resume)
		default:
			return OpenReply{Opened: true, Message: "Switched to " + tab + "." + confirmation}
		}
	}
	if editor, ok := terminal.EditorName(app); ok {
		target, known := editorOpener(editor, placed.host, processes)
		var err error
		if folder == "" || !known {
			// No window can be chosen; the app still comes forward.
			if err = launcher.ActivateApp(ctx, target); err == nil {
				err = terminal.ErrNoProjectWindow
			}
		} else {
			err = launcher.OpenFolder(ctx, target, folder)
		}
		if errors.Is(err, terminal.ErrNoProjectWindow) {
			return switchThere(fmt.Sprintf("Brought %s to the front, but could not tell which of its windows runs it. %s on %s (process %d).", app, where, tty, pid))
		}
		if err != nil {
			return switchThere(fmt.Sprintf("%s in %s's terminal on %s (process %d). Switch to it there.", where, app, tty, pid))
		}
		return switchThere(fmt.Sprintf("Brought its %s window to the front, but the terminal inside it cannot be selected from outside. %s on %s (process %d).", app, where, tty, pid))
	}
	if app == "" {
		return resumeElsewhere(fmt.Sprintf("%s on %s (process %d) in an app this version cannot switch to. Switch to it there.", where, tty, pid), resume)
	}
	if err := launcher.ActivateApp(ctx, app); err != nil {
		if setupNeeded {
			return switchThere(fmt.Sprintf("%s in %s on %s (process %d), but %s. Switch to it there.", where, app, tty, pid, cannot))
		}
		return switchThere(fmt.Sprintf("%s in %s on %s (process %d). Switch to it there.", where, app, tty, pid))
	}
	return switchThere(fmt.Sprintf("Brought %s to the front, but %s. %s on %s (process %d).", app, cannot, where, tty, pid))
}

// TitleTab gives the tab that runs a live session the name the person
// chose. It does nothing for a session that ended or runs where no tab
// can be named.
func TitleTab(ctx context.Context, c Conversation, processes Processes, launcher Launcher, title string) error {
	if _, ok := tabOf(c); !ok || !stillRuns(c, processes) {
		return nil
	}
	ok, err := launcher.TitleTab(ctx, c.placed.host.App, c.placed.host.TTY, title)
	if err == nil && !ok {
		err = fmt.Errorf("no %s tab shows %s", c.placed.host.App, terminal.ShortTTY(c.placed.host.TTY))
	}
	return err
}

// tabOf is the tab of an app that supports tab control that shows c's live session
// on one exact tty.
func tabOf(c Conversation) (terminalHost, bool) {
	if c.process == nil || c.placed == nil || len(c.placed.ttys) > 0 || !terminal.SupportsTabs(c.placed.host.App) {
		return terminalHost{}, false
	}
	return c.placed.host, true
}

// stillRuns reports whether the session tabOf placed still runs, and
// for Codex whether its terminal client does.
func stillRuns(c Conversation, processes Processes) bool {
	return processes.Alive(c.process.PID, c.process.ProcStart) && (c.Tool != ToolCodex || c.placed.clientStillRuns(c.process.PID, processes))
}

func (p placement) clientStillRuns(holderPID int, processes Processes) bool {
	return p.process.PID == holderPID || processes.Alive(p.process.PID, p.process.ProcStart)
}

func shortTTYs(ttys []string) []string {
	short := make([]string, len(ttys))
	for i, tty := range ttys {
		short[i] = terminal.ShortTTY(tty)
	}
	return short
}

func checkedLink(link string) error {
	return terminal.CheckLink(link, isSessionWebLink)
}

func isSessionWebLink(link string) bool {
	return cloudSessionLinkPattern.MatchString(link) || chatGPTLinkPattern.MatchString(link)
}
