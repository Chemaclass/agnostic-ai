package hookrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

// DefaultTimeout is how long target waits for a command hook on event
// that sets no timeout: 600 seconds on Codex (1 on SessionEnd and
// Interrupt), 60 on Gemini CLI
// (gemini-cli c6bccb7 hookRunner.ts DEFAULT_HOOK_TIMEOUT), and on Claude
// Code 600, lowered to 30 on UserPromptSubmit, PreModelSwitch, and
// PostModelSwitch and to 10 on MessageDisplay (code.claude.com/docs/en/hooks).
func DefaultTimeout(target, event string) time.Duration {
	if d, ok := otherDefaultTimeouts[target]; ok {
		return d
	}
	switch {
	case target == "codex" && (event == "SessionEnd" || event == "Interrupt"):
		return time.Second
	case target == "gemini":
		return 60 * time.Second
	case target != "claude":
		return 600 * time.Second
	case event == "MessageDisplay":
		return 10 * time.Second
	case event == "UserPromptSubmit" || event == "PreModelSwitch" || event == "PostModelSwitch":
		return 30 * time.Second
	}
	return 600 * time.Second
}

// CommandTimeout applies the native default and event limits to a command.
func CommandTimeout(target, event string, timeout time.Duration) time.Duration {
	if timeout <= 0 {
		timeout = DefaultTimeout(target, event)
	}
	if target == "codex" && (event == "SessionEnd" || event == "Interrupt") {
		return min(timeout, 3*time.Second)
	}
	return timeout
}

// Handler is one command a target runs for a hook, as sync writes it.
type Handler struct {
	Command string
	// Args switches a Claude Code hook to exec form.
	Args []string
	// Exec is Copilot's exec form: Command runs with Args and no shell.
	Exec bool
	// Cwd is Copilot's cwd: relative to the repository root, or absolute.
	Cwd string
	// Shell is Claude Code's `shell`; "powershell" leaves bash.
	Shell string
	// CommandWindows is what Codex runs on Windows.
	CommandWindows string
	// Env is what the handler's own env adds, as on Gemini CLI.
	Env map[string]string
	// Timeout is the timeout sync writes on the handler; zero when it
	// writes none and the target's default applies.
	Timeout time.Duration
	// If is Claude Code's `if` permission rule.
	If string
	// FailClosed is a failed run that blocks: Goose's `on_failure: block`,
	// Cursor's `failClosed`, and Claude Code's and Factory's
	// `onFailure: "block"`.
	FailClosed bool
	// Script is the body of Cline's event script; Command is its path.
	Script string
	// Agent is a Kiro agent action, which sends the agent a prompt and
	// runs no command.
	Agent bool
	// Confirm is Kiro's `confirm`: Kiro asks the user before it runs.
	Confirm bool
	// Untimed is Kiro's `timeout: 0`, which waits with no limit.
	Untimed bool
}

// Argv returns the process target starts for h on goos. Claude Code runs
// shell-form hooks with bash (Git Bash on Windows). Codex runs command
// through a POSIX shell, and commandWindows through PowerShell.
func Argv(target, goos string, h Handler) []string {
	if argv, ok := otherArgv(target, goos, h); ok {
		return argv
	}
	switch {
	case target == "gemini" && goos == "windows":
		// shell-utils.ts falls back to Windows PowerShell, and
		// hookRunner.ts appends the exit code check.
		return []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", h.Command + "; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }"}
	case target == "gemini":
		return []string{"bash", "-c", h.Command}
	case target == "codex" && goos == "windows":
		return []string{"powershell.exe", "-NoProfile", "-Command", h.CommandWindows}
	case target == "codex":
		return []string{"sh", "-c", h.Command}
	case len(h.Args) > 0:
		return append([]string{h.Command}, h.Args...)
	case h.Shell == "powershell" && goos == "windows":
		return []string{"powershell.exe", "-NoProfile", "-Command", h.Command}
	case target == "claude" && goos == "windows":
		if bash := gitBash(); bash != "" {
			return []string{bash, "-c", h.Command}
		}
		if h.Shell == "" {
			return []string{"powershell.exe", "-NoProfile", "-Command", h.Command}
		}
	case h.Shell == "powershell":
		return []string{"pwsh", "-NoProfile", "-Command", h.Command}
	}
	return []string{"bash", "-c", h.Command}
}

// Result is what one hook process did. StartErr is set when it never
// started, such as a missing executable.
type Result struct {
	Exit     int
	Stdout   string
	Stderr   string
	Elapsed  time.Duration
	TimedOut bool
	StartErr error
	// FromPath names the commands a Crush hook ran from PATH that Crush
	// runs as its own Go programs.
	FromPath []string
}

// Run starts argv in dir with env and stdin, and kills it, with any
// child it started, once timeout passes.
func Run(argv []string, dir string, env []string, stdin []byte, timeout time.Duration) Result {
	argv, cleanup, err := gitBashScript(argv)
	if err != nil {
		return Result{StartErr: err}
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// A grandchild that outlives the kill still holds the output pipes.
	cmd.WaitDelay = time.Second
	start := time.Now()
	tree, err := ownedprocess.Start(ctx, cmd, ownedprocess.KeepNaturalExit)
	if err == nil {
		err = cmd.Wait()
	}
	r := Result{Stdout: stdout.String(), Stderr: stderr.String(), Elapsed: time.Since(start)}
	if tree != nil {
		_ = tree.Reap()
	}
	switch {
	case tree == nil || cmd.ProcessState == nil:
		r.StartErr = err
	// A hook that exited on its own before the deadline is no timeout,
	// even when a child it left in the background held the pipes past it.
	case hookTimedOut(ctx.Err(), cmd.ProcessState.Exited(), tree.CanceledLeader(), runtime.GOOS):
		r.TimedOut = true
	default:
		r.Exit = cmd.ProcessState.ExitCode()
	}
	return r
}

func hookTimedOut(ctxErr error, exited, killed bool, goos string) bool {
	return errors.Is(ctxErr, context.DeadlineExceeded) && (!exited || goos == "windows" && killed)
}

// Decision is what the target does with a hook's result.
type Decision string

// Allow lets the event proceed, Block stops it, Error is a failure the
// target reports and moves past, and Timeout is a hook it canceled.
const (
	Allow   Decision = "allow"
	Block   Decision = "block"
	Error   Decision = "error"
	Timeout Decision = "timeout"
)

// nonBlockingEvents show exit 2's stderr to the user but cannot stop
// anything, in Claude Code and Codex alike.
var nonBlockingEvents = []string{"SessionStart", "SessionEnd", "Notification", "PreCompact", "PostCompact"}

// Decide reads a result the way Claude Code and Codex do: exit 2 blocks,
// another non-zero exit is an error, and exit 0 may carry a JSON reply
// that denies, blocks, or stops.
func Decide(target, event string, r Result) Decision {
	if target == "gemini" {
		return decideGemini(event, r)
	}
	switch {
	case r.TimedOut:
		return Timeout
	case r.StartErr != nil:
		return Error
	case r.Exit == 2 && slices.Contains(nonBlockingEvents, event):
		return Error
	case r.Exit == 2:
		return Block
	case r.Exit != 0:
		return Error
	}
	reply, ok := readReply(r)
	if ok && (reply.HookSpecificOutput.PermissionDecision == "deny" || reply.Decision == "block" ||
		(reply.Continue != nil && !*reply.Continue)) {
		return Block
	}
	return Allow
}

// decideClaude is Decide plus Claude Code's `onFailure: "block"`: a hook
// that cannot start, times out, or exits with a code other than 0 or 2
// blocks the action instead of letting it through, on events that can
// block at all.
func decideClaude(event string, h Handler, r Result) Decision {
	d := Decide("claude", event, r)
	if h.FailClosed && (d == Error || d == Timeout) && !slices.Contains(nonBlockingEvents, event) {
		return Block
	}
	return d
}

// contextEvents add a hook's plain stdout on exit 0 to the session.
var contextEvents = []string{"SessionStart", "UserPromptSubmit"}

// AddsContext reports whether the target adds the hook's output to what
// the model sees: plain stdout on a context event, or a JSON reply's
// additionalContext.
func AddsContext(target, event string, r Result) bool {
	switch target {
	case "gemini":
		return geminiAddsContext(r)
	case "goose":
		return false
	case "crush":
		return crushAddsContext(r)
	case "factory":
		return factoryAddsContext(event, r)
	case "copilot":
		return copilotAddsContext(event, r)
	case "antigravity":
		return antigravityAddsContext(event, r)
	case "cline":
		return readCline(event, r).context
	case "kiro":
		return kiroAddsContext(event, r)
	case "windsurf":
		return windsurfAddsContext(event, r)
	case "cursor":
		var reply struct {
			AdditionalContext string `json:"additional_context"`
		}
		return !r.TimedOut && r.Exit == 0 && json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &reply) == nil && reply.AdditionalContext != ""
	case "openhands":
		// The SDK delivers additionalContext on UserPromptSubmit, Stop and
		// SessionStart (queued, then sent after the system prompt); other
		// events just log a HookExecutionEvent.
		if event != "UserPromptSubmit" && event != "Stop" && event != "SessionStart" {
			return false
		}
		var reply struct {
			AdditionalContext string `json:"additionalContext"`
		}
		return !r.TimedOut && json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &reply) == nil && reply.AdditionalContext != ""
	case "trae":
		if r.TimedOut || r.StartErr != nil || r.Exit != 0 {
			return false
		}
		if !slices.Contains([]string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse"}, event) {
			return false
		}
		if reply, ok := readReply(r); ok {
			return reply.HookSpecificOutput.AdditionalContext != ""
		}
		return slices.Contains(contextEvents, event) && strings.TrimSpace(r.Stdout) != ""
	}
	if r.TimedOut || r.StartErr != nil || r.Exit != 0 {
		return false
	}
	if reply, ok := readReply(r); ok {
		return reply.HookSpecificOutput.AdditionalContext != ""
	}
	return slices.Contains(contextEvents, event) && strings.TrimSpace(r.Stdout) != ""
}

type hookReply struct {
	Continue           *bool  `json:"continue"`
	Decision           string `json:"decision"`
	HookSpecificOutput struct {
		PermissionDecision string `json:"permissionDecision"`
		AdditionalContext  string `json:"additionalContext"`
		Decision           string `json:"decision"`
	} `json:"hookSpecificOutput"`
}

func readReply(r Result) (hookReply, bool) {
	var reply hookReply
	out := strings.TrimSpace(r.Stdout)
	if !strings.HasPrefix(out, "{") || json.Unmarshal([]byte(out), &reply) != nil {
		return reply, false
	}
	return reply, true
}

// gitBash is the bash.exe Claude Code runs shell-form hooks with on
// Windows, or "" when Git Bash is not installed and Claude Code falls back
// to PowerShell (code.claude.com/docs/en/hooks, `shell`). The first `bash`
// on PATH can be WSL's launcher, which re-reads quotes, so the lookup
// follows Claude Code's: CLAUDE_CODE_GIT_BASH_PATH, then the Git install
// that holds git.exe.
var gitBash = func() string {
	if path := os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"); isFile(path) {
		return path
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	return gitBashBeside(git)
}

// gitBashBeside finds bin\bash.exe in the Git for Windows install that
// holds git: git sits in its cmd\ or bin\ directory, or in the bin\ of
// an MSYS2 environment such as mingw64\ or, in newer releases, ucrt64\.
func gitBashBeside(git string) string {
	dir := filepath.Dir(git)
	root := filepath.Dir(dir)
	switch base := strings.ToLower(filepath.Base(dir)); {
	case base == "cmd", base == "bin" && !msysEnvironment(filepath.Base(root)):
	case base == "bin":
		root = filepath.Dir(root)
	default:
		return ""
	}
	if bash := filepath.Join(root, "bin", "bash.exe"); isFile(bash) {
		return bash
	}
	return ""
}

func msysEnvironment(name string) bool {
	switch strings.ToLower(name) {
	case "mingw64", "mingw32", "ucrt64", "clang64", "clang32", "clangarm64":
		return true
	}
	return false
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return path != "" && err == nil && !info.IsDir()
}

// gitBashScript hands a Git Bash `-c` command over as a script file. The
// MSYS2 runtime reads a Windows command line its own way and can end a
// quoted argument at an escaped `"` (winsup/cygwin/dcrt0.cc, quoted), so
// `"$CLAUDE_PROJECT_DIR/x.sh"` would reach bash with its quotes unbalanced.
// A file needs no quoting. Every other argv is returned as is.
func gitBashScript(argv []string) ([]string, func(), error) {
	if len(argv) != 3 || argv[1] != "-c" || !strings.HasSuffix(strings.ToLower(strings.ReplaceAll(argv[0], `\`, "/")), "/bash.exe") {
		return argv, func() {}, nil
	}
	f, err := os.CreateTemp("", "agnostic-ai-hook-*.sh")
	if err != nil {
		return nil, nil, err
	}
	_, werr := f.WriteString(argv[2] + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	if werr != nil {
		cleanup()
		return nil, nil, werr
	}
	return []string{argv[0], f.Name()}, cleanup, nil
}
