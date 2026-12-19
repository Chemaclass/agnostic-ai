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

type runtimeRules struct {
	timeout          time.Duration
	eventTimeout     func(event string) (fallback, limit time.Duration)
	timeoutNote      func(event string, specTimeout time.Duration) string
	argv             func(goos string, h Handler) []string
	rawCmdLine       func(goos string, h Handler) bool
	gitBashOnWindows bool
	decide           func(event string, r Result) Decision
	decideHandler    func(event string, h Handler, r Result) Decision
	addsContext      func(event string, r Result) bool
	notes            func(event string, r Result) ([]string, string)
	adjust           func(event string, body []byte, d Decision, r Result) (Decision, []string, bool)
}

// DefaultTimeout is how long the target waits when a command sets no timeout.
func DefaultTimeout(target, event string) time.Duration {
	timeout, _ := rulesFor(target).runtime.timeouts(event)
	return timeout
}

// TimeoutNote says when hook run stops a command sooner than the timeout
// its spec sets, or "" when it does not.
func TimeoutNote(target, event string, specTimeout time.Duration) string {
	if note := rulesFor(target).runtime.timeoutNote; note != nil {
		return note(event, specTimeout)
	}
	return ""
}

// CommandTimeout applies the native default and event limits to a command.
func CommandTimeout(target, event string, timeout time.Duration) time.Duration {
	fallback, limit := rulesFor(target).runtime.timeouts(event)
	if timeout <= 0 {
		timeout = fallback
	}
	if limit > 0 {
		return min(timeout, limit)
	}
	return timeout
}

func (r runtimeRules) timeouts(event string) (fallback, limit time.Duration) {
	if r.eventTimeout != nil {
		fallback, limit = r.eventTimeout(event)
	}
	if fallback == 0 {
		fallback = r.timeout
	}
	if fallback == 0 {
		fallback = 600 * time.Second
	}
	return fallback, limit
}

func claudeEventTimeout(event string) (time.Duration, time.Duration) {
	switch event {
	case "MessageDisplay":
		return 10 * time.Second, 0
	case "UserPromptSubmit", "PreModelSwitch", "PostModelSwitch":
		return 30 * time.Second, 0
	}
	return 0, 0
}

func codexEventTimeout(event string) (time.Duration, time.Duration) {
	if event == "SessionEnd" || event == "Interrupt" {
		return time.Second, 3 * time.Second
	}
	return 0, 0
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
	case len(h.Args) > 0:
		return append([]string{h.Command}, h.Args...)
	case h.Shell == "powershell" && goos == "windows":
		return []string{"powershell.exe", "-NoProfile", "-Command", h.Command}
	case rulesFor(target).runtime.gitBashOnWindows && goos == "windows":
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
	return run(argv, false, dir, env, stdin, timeout)
}

// RunHandler runs h as target starts it on goos. A target whose rules ask
// for it hands cmd.exe its command line unescaped.
func RunHandler(target, goos string, h Handler, dir string, env []string, stdin []byte, timeout time.Duration) Result {
	raw := rulesFor(target).runtime.rawCmdLine
	return run(Argv(target, goos, h), raw != nil && raw(goos, h), dir, env, stdin, timeout)
}

func run(argv []string, rawCmd bool, dir string, env []string, stdin []byte, timeout time.Duration) Result {
	argv, cleanup, err := gitBashScript(argv)
	if err != nil {
		return Result{StartErr: err}
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if rawCmd {
		rawCmdLine(cmd, argv)
	}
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
	return rulesFor(target).runtime.decision(event, r)
}

func (rules runtimeRules) decision(event string, r Result) Decision {
	if rules.decide != nil {
		return rules.decide(event, r)
	}
	return decideDefault(event, r)
}

func decideDefault(event string, r Result) Decision {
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
	d := decideDefault(event, r)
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
	if add := rulesFor(target).runtime.addsContext; add != nil {
		return add(event, r)
	}
	return defaultAddsContext(event, r)
}

func geminiContext(_ string, r Result) bool      { return geminiAddsContext(r) }
func crushResultContext(_ string, r Result) bool { return crushAddsContext(r) }
func noHookContext(string, Result) bool          { return false }

func clineResultContext(event string, r Result) bool { return readCline(event, r).context }

func cursorAddsContext(_ string, r Result) bool {
	var reply struct {
		AdditionalContext string `json:"additional_context"`
	}
	return !r.TimedOut && r.Exit == 0 && json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &reply) == nil && reply.AdditionalContext != ""
}

func openHandsAddsContext(event string, r Result) bool {
	// Other events only log a HookExecutionEvent.
	if event != "UserPromptSubmit" && event != "Stop" && event != "SessionStart" {
		return false
	}
	var reply struct {
		AdditionalContext string `json:"additionalContext"`
	}
	return !r.TimedOut && json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &reply) == nil && reply.AdditionalContext != ""
}

func traeAddsContext(event string, r Result) bool {
	return slices.Contains([]string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse"}, event) && defaultAddsContext(event, r)
}

func defaultAddsContext(event string, r Result) bool {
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
