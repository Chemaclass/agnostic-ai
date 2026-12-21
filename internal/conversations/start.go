package conversations

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

// BriefLimit bounds a brief, the new conversation's first prompt, in bytes.
const BriefLimit = 4096

// briefFileLimit bounds what the runner reads of a brief file. JSON
// writes a control character as six bytes, so a full brief can grow to
// six times its size.
const briefFileLimit = 8 * BriefLimit

// briefsKept is how long a brief no tab ran stays before a later start
// removes it.
const briefsKept = 24 * time.Hour

// briefFile is the name of a one-time brief: 32 hex digits.
var briefFile = regexp.MustCompile(`^([0-9a-f]{32})\.json$`)

var briefID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// startCommands are the tools a conversation can start in, by the
// command that starts each with a first prompt as its one argument.
var startCommands = map[Tool]string{ToolClaude: "claude", ToolCodex: "codex", ToolCursor: "cursor-agent"}

// DefaultBriefsDir is where one-time briefs wait for their tab, beside
// the marks file.
func DefaultBriefsDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "agnostic-ai", "conversation-briefs")
}

// storedBrief is what a one-time brief file holds.
type storedBrief struct {
	Tool   Tool   `json:"tool"`
	Prompt string `json:"prompt"`
	// ClaudeConfigDir is the CLAUDE_CONFIG_DIR a Claude Code child of a
	// Claude Code parent runs with, the parent's own: a folder, or "" for
	// none. Nil keeps the tab's own.
	ClaudeConfigDir *string `json:"claudeConfigDir,omitempty"`
}

// Starter starts a conversation linked to the one it runs in, in a new
// terminal tab. The brief never enters a shell or AppleScript string:
// the tab runs a fixed command that names a one-time brief file, and
// BriefRunner starts the tool with the brief as one argument.
type Starter struct {
	Stores    Stores
	Processes Processes
	Launcher  Launcher
	// LookPath finds a command, as exec.LookPath does.
	LookPath func(string) (string, error)
	Getenv   func(string) string
	// BriefsDir holds the one-time brief files.
	BriefsDir string
	Now       func() time.Time
}

// StartRequest is one conversation to start.
type StartRequest struct {
	// Tool is the new conversation's tool; empty uses the parent's.
	Tool Tool
	// Folder is where it starts.
	Folder string
	Brief  string
	// Self is this agnostic-ai binary, which the new tab runs.
	Self string
	// PID is the process that asks; its ancestors name the parent.
	PID int
}

// StartReply says what started, and where.
type StartReply struct {
	Parent  Ref
	Tool    Tool
	Message string
}

// StartsTool reports whether Start can open a conversation in tool.
func StartsTool(tool Tool) bool {
	_, known := startCommands[tool]
	return known
}

// Start checks the brief, the parent and the tool, writes the brief,
// and opens the tab. Nothing is written or opened when a check fails.
// When the tab cannot be opened, the error holds the line that runs
// the brief by hand.
func (s Starter) Start(ctx context.Context, req StartRequest) (StartReply, error) {
	if _, known := startCommands[req.Tool]; req.Tool != "" && !known {
		return StartReply{}, fmt.Errorf("unknown tool %q: use claude, codex or cursor", req.Tool)
	}
	for what, value := range map[string]string{"folder": req.Folder, "agnostic-ai path": req.Self} {
		if hasControl(value) {
			return StartReply{}, fmt.Errorf("the %s %q holds a control character, which a terminal would act on as it is typed; nothing started", what, value)
		}
		if ambiguousTerminalPath(shellSystem, value) {
			return StartReply{}, fmt.Errorf("the %s %s", what, ambiguousTerminalPathReason)
		}
	}
	brief := strings.TrimSpace(req.Brief)
	if brief == "" {
		return StartReply{}, errors.New("no brief: a conversation never starts without one; pass it on standard input or with --brief-file")
	}
	if strings.ContainsRune(brief, 0) || !utf8.ValidString(brief) {
		return StartReply{}, errors.New("the brief holds a null byte or text that is not UTF-8; a tool cannot take it as its first prompt")
	}
	if len(brief) > BriefLimit {
		return StartReply{}, fmt.Errorf("the brief is %d bytes; keep it to %d", len(brief), BriefLimit)
	}
	table, err := s.Processes.Table()
	if err != nil {
		return StartReply{}, fmt.Errorf("could not read the process table: %w", err)
	}
	parent, _, err := currentSession(table, s.Processes, s.Stores, s.Getenv, req.PID)
	if err != nil {
		return StartReply{}, err
	}
	tool := req.Tool
	if tool == "" {
		tool = parent.Tool
	}
	command, ok := startCommands[tool]
	if !ok {
		return StartReply{}, fmt.Errorf("a conversation cannot start in %s", tool)
	}
	configDir, err := s.parentClaudeConfigDir(parent, tool)
	if err != nil {
		return StartReply{}, err
	}
	found, err := s.LookPath(command)
	if err != nil {
		return StartReply{}, fmt.Errorf("%s is not installed: no %s command on PATH", tool.Label(), command)
	}
	if err := toolRunnable(shellSystem, found); err != nil {
		return StartReply{}, err
	}
	s.sweepBriefs()
	id, err := s.writeBrief(storedBrief{Tool: tool, Prompt: linkLine(parent) + "\n\n" + brief, ClaudeConfigDir: configDir})
	if err != nil {
		return StartReply{}, fmt.Errorf("could not save the brief: %w", err)
	}
	line := resumeIn(req.Folder, shellQuote(req.Self)+" conversations run "+id)
	opened := openInTab(ctx, s.Launcher, terminalAppOf(table, req.PID, s.Getenv), line)
	if opened.err != nil {
		return StartReply{}, notOpened(opened, line)
	}
	where := fmt.Sprintf("a new %s tab", opened.app)
	if opened.window {
		where = "a new " + windowName() + " window"
	}
	in := ""
	if req.Folder != "" {
		in = " in " + req.Folder
	}
	return StartReply{
		Parent:  parent,
		Tool:    tool,
		Message: fmt.Sprintf("Started %s in %s%s, linked to %s:%s.", tool.Label(), where, in, parent.Tool, parent.ID),
	}, nil
}

// parentClaudeConfigDir is the CLAUDE_CONFIG_DIR a Claude Code child of
// a Claude Code parent runs with: the parent's, which this command
// inherits, as written, or "" for none. A new tab's shell starts
// without the parent's environment, so the child would open in another
// account. A relative folder is the one the parent's session file was
// just found in, from this command's folder. Other parents and children
// keep the tab's own.
func (s Starter) parentClaudeConfigDir(parent Ref, tool Tool) (*string, error) {
	if parent.Tool != ToolClaude || tool != ToolClaude {
		return nil, nil
	}
	dir := s.Getenv(claudeConfigVariable)
	if dir != "" && !filepath.IsAbs(dir) {
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return nil, fmt.Errorf("could not find the folder %s %q names: %w", claudeConfigVariable, dir, err)
		}
		dir = absolute
	}
	return &dir, nil
}

func notOpened(opened tabOpening, line string) error {
	byHand := "run this line in a terminal: " + line
	switch {
	case errors.Is(opened.err, errNotHere):
		return errors.New("this system cannot open a terminal tab; " + byHand)
	case errors.Is(opened.err, terminal.ErrKonsoleCommandsOff):
		return errors.New("opened a Konsole tab in its folder, but " + opened.err.Error() + "; or run this line there: " + line)
	case errors.Is(opened.err, errAutomationDenied):
		return fmt.Errorf("macOS blocked opening %s; allow the terminal that runs this command to control %s in System Settings › Privacy & Security › Automation, or %s", opened.app, opened.app, byHand)
	case errors.Is(opened.err, context.DeadlineExceeded):
		return fmt.Errorf("macOS is waiting for you to allow control of %s; answer its prompt, or %s", opened.app, byHand)
	case opened.window:
		return fmt.Errorf("could not open a %s window (%v); %s", windowName(), opened.err, byHand) //nolint:errorlint // opened.err can be an osascript *exec.ExitError; wrapping it would make main exit with that code
	default:
		return fmt.Errorf("could not open a %s tab (%v); %s", opened.app, opened.err, byHand) //nolint:errorlint // opened.err can be an osascript *exec.ExitError; wrapping it would make main exit with that code
	}
}

// windowName is what opens when no tab does.
func windowName() string {
	if shellSystem == "windows" {
		return "PowerShell"
	}
	return "Terminal"
}

// terminalAppOf is the app that shows the terminal pid runs in: the
// nearest ancestor with a terminal names it. A Codex thread runs its
// commands from a background process with none, so TERM_PROGRAM, which
// it inherits, says it then.
func terminalAppOf(table []ProcessInfo, pid int, getenv func(string) string) string {
	byPID := make(map[int]ProcessInfo, len(table))
	for _, process := range table {
		byPID[process.PID] = process
	}
	process, found := byPID[pid]
	for range maxSessionAncestors {
		if !found {
			break
		}
		if process.TTY != "" {
			if host, ok := hostOf(table, process.PID); ok {
				return host.App
			}
			break
		}
		process, found = byPID[process.PPID]
	}
	switch getenv("TERM_PROGRAM") {
	case "ghostty":
		return "Ghostty"
	case "Apple_Terminal":
		return "Terminal"
	case "iTerm.app":
		return "iTerm"
	case "WezTerm":
		return "WezTerm"
	}
	return ""
}

// briefsFolder makes the folder that holds briefs, readable by its
// owner only, and refuses one that is a link or another user's.
func (s Starter) briefsFolder() error {
	if s.BriefsDir == "" {
		return errors.New("no folder for briefs on this system")
	}
	if err := os.MkdirAll(s.BriefsDir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(s.BriefsDir)
	if err != nil {
		return err
	}
	if !info.IsDir() || !ownedByMe(info) {
		return fmt.Errorf("%s is not a folder of this user", s.BriefsDir)
	}
	if info.Mode().Perm() != 0o700 {
		return os.Chmod(s.BriefsDir, 0o700)
	}
	return nil
}

// writeBrief saves brief under a new random name, readable by its
// owner only, and returns that name's id.
func (s Starter) writeBrief(brief storedBrief) (string, error) {
	if err := s.briefsFolder(); err != nil {
		return "", err
	}
	data, err := encodeBrief(brief)
	if err != nil {
		return "", err
	}
	random := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, random); err != nil {
		return "", err
	}
	id := hex.EncodeToString(random)
	if err := writeNewFile(filepath.Join(s.BriefsDir, id+".json"), data); err != nil {
		return "", err
	}
	return id, nil
}

func encodeBrief(brief storedBrief) ([]byte, error) {
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(brief)
	return data.Bytes(), err
}

func writeNewFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// sweepBriefs removes briefs no tab ran within a day.
func (s Starter) sweepBriefs() {
	entries, err := os.ReadDir(s.BriefsDir)
	if err != nil {
		return
	}
	cutoff := s.Now().Add(-briefsKept)
	for _, entry := range entries {
		if !briefFile.MatchString(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		if info, err := entry.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(s.BriefsDir, entry.Name()))
		}
	}
}

// BriefRunner runs a one-time brief in the tab a start opened: it reads
// and removes the brief, then runs the tool, the brief its one argument.
type BriefRunner struct {
	BriefsDir string
	LookPath  func(string) (string, error)
	// Exec hands this process to path, as ExecTool does. An error that
	// wraps errToolNotStarted keeps the brief.
	Exec    func(path string, argv, env []string) error
	Environ func() []string
}

// Run starts the brief id names. The id is checked before any path is
// built from it. The brief is removed only once it is read whole and its
// tool is found, just before the tool starts, so it runs once and a
// failed check leaves it for another try.
func (r BriefRunner) Run(id string) error {
	if !briefID.MatchString(id) {
		return fmt.Errorf("%q is not a brief id", id)
	}
	if r.BriefsDir == "" {
		return errors.New("no folder for briefs on this system; nothing started")
	}
	path := filepath.Join(r.BriefsDir, id+".json")
	brief, err := readBriefFile(path)
	if err != nil {
		return err
	}
	command, ok := startCommands[brief.Tool]
	if !ok || !strings.HasPrefix(brief.Prompt, linkWord) {
		return errors.New("the brief names no tool this version starts")
	}
	if dir := brief.ClaudeConfigDir; dir != nil && (brief.Tool != ToolClaude || strings.ContainsRune(*dir, 0) || (*dir != "" && !filepath.IsAbs(*dir))) {
		return fmt.Errorf("the brief %s names a Claude Code config folder this version does not start in", path)
	}
	found, err := r.LookPath(command)
	if err != nil {
		return fmt.Errorf("%s is not installed: no %s command on PATH; the brief is kept for a day", brief.Tool.Label(), command)
	}
	if err := toolRunnable(shellSystem, found); err != nil {
		return fmt.Errorf("%w; the brief is kept for a day", err)
	}
	data, err := encodeBrief(brief)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	environ := r.Environ()
	if brief.ClaudeConfigDir != nil {
		environ = withClaudeConfigDir(environ, *brief.ClaudeConfigDir)
	}
	err = r.Exec(found, []string{command, brief.Prompt}, environ)
	if !errors.Is(err, errToolNotStarted) {
		return err
	}
	if restoreErr := writeNewFile(path, data); restoreErr != nil {
		return errors.Join(err, fmt.Errorf("the brief could not be saved again: %w", restoreErr))
	}
	return fmt.Errorf("%w; the brief is kept for a day", err)
}

// readBriefFile reads the brief at path. It refuses a link, a file of
// another user, and one others can read.
func readBriefFile(path string) (storedBrief, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return storedBrief{}, errors.New("this brief was already used or has expired; nothing started")
	}
	if err != nil {
		return storedBrief{}, err
	}
	switch {
	case !info.Mode().IsRegular():
		return storedBrief{}, fmt.Errorf("%s is not a regular file; nothing started", path)
	case !ownedByMe(info):
		return storedBrief{}, fmt.Errorf("%s belongs to another user; nothing started", path)
	case readableByOthers(info):
		return storedBrief{}, fmt.Errorf("others can read %s; nothing started", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return storedBrief{}, err
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return storedBrief{}, fmt.Errorf("%s changed while it was read; nothing started", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, briefFileLimit+1))
	if err != nil {
		return storedBrief{}, err
	}
	if len(data) > briefFileLimit {
		return storedBrief{}, fmt.Errorf("%s is larger than a brief; nothing started", path)
	}
	var brief storedBrief
	if err := json.Unmarshal(data, &brief); err != nil {
		return storedBrief{}, fmt.Errorf("%s is not a brief: %w", path, err)
	}
	return brief, nil
}
