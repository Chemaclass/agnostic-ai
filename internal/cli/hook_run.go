package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/adapters/crush"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kiro"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/permrule"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// claudeProjectDirEnv is the project root Claude Code gives every hook.
const claudeProjectDirEnv = "CLAUDE_PROJECT_DIR"

// notRun is the decision of a target hook run cannot run the hook for.
const notRun hookrun.Decision = "not run"

func newHookRunCmd() *cobra.Command {
	var only []string
	var in hookrun.Input
	var payloadFile, expect, format, hookRuntime string
	var includeAssumed, jsonOut bool
	cmd := &cobra.Command{
		Use:   "run <hook>",
		Short: "Run a hook spec with each target's payload and report what each target decides.",
		Long: "Runs the hook spec named <hook> once for every target it reaches, with the payload, " +
			"environment, shell, and timeout that target gives it, from the project root. " +
			"Builds payloads for " + strings.Join(slices.Sorted(slices.Values(hookrun.Targets())), ", ") + "; other targets are listed as not run. " +
			"Prints each command's decision (allow, block, error, or timeout), exit code, time, stdout, and stderr, " +
			"and warns when the synced native file does not run the command the spec produces. " +
			"--format json (or --json) prints one object per target instead. " +
			"A target whose docs leave out its shell, working directory, or default timeout runs on stated assumptions, marked (assumed: ...); " +
			"its result is shown but not counted unless --include-assumed is passed, and a disagreement prints a warning. " +
			"Exits 1 when a counted command times out or errors, when counted targets decide differently, or when a decision differs from --expect. " +
			"Run sync first: commands run the scripts sync copied into each target's hook directory.",
		Example: `  # Check that one protect-files hook blocks on Claude Code and Codex alike
  agnostic-ai hook run protect-files --edit .github/workflows/tests.yml --expect block

  # A Bash guard, on Codex only
  agnostic-ai hook run guard --target codex --bash "git push --force"

  # An event with no payload builder
  agnostic-ai hook run on-stop --payload stop.json

  # Per-target results for a CI job
  agnostic-ai hook run protect-files --edit .env --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			only = onceEach(only)
			// An empty --prompt is still a prompt the builders must see.
			in.PromptSet = cmd.Flags().Changed("prompt")
			if hookRuntime != "" && hookRuntime != "vscode" {
				return errs.Coded(errs.CodeFlagConflict, "--runtime: expected vscode, got %q", hookRuntime)
			}
			if hookRuntime == "vscode" && (len(only) != 1 || only[0] != "cline") {
				return errs.Coded(errs.CodeFlagConflict, "runtime vscode requires --target cline")
			}
			if expect != "" && expect != string(hookrun.Allow) && expect != string(hookrun.Block) {
				return errs.Coded(errs.CodeFlagConflict, "--expect: expected allow or block, got %q", expect)
			}
			format, err := formatWithJSONFlag(cmd, format, jsonOut, "json")
			if err != nil {
				return err
			}
			if format != "text" && format != "json" {
				return errs.Coded(errs.CodeFlagConflict, "--format: expected %q or %q, got %q", "text", "json", format)
			}
			if payloadFile != "" {
				raw, err := readHookRunPayload(cmd, payloadFile)
				if err != nil {
					return err
				}
				in.Raw = raw
			}
			// Some targets build their payload apart from the shared
			// input check, so the conflict is caught here for all.
			if in.Edit != "" && in.Bash != "" {
				return errs.Coded(errs.CodeFlagConflict, "--edit and --bash are mutually exclusive")
			}
			cfg, b, err := loadProjectFor(cmd, ".")
			if err != nil {
				return err
			}
			hook, ok := findHook(b, args[0])
			if !ok {
				return noHookError(args[0], b.Hooks)
			}
			targets := slices.DeleteFunc(slices.Clone(cfg.Targets), func(t string) bool { return !hook.EmitsTo(t) })
			for _, t := range only {
				// A name the project configures needs no adapter here: an
				// external one this machine lacks is reported as not run.
				if !slices.Contains(cfg.Targets, t) {
					if _, err := adapters.Resolve(t); err != nil {
						return err
					}
				}
				if !slices.Contains(targets, t) {
					return errs.Coded(errs.CodeFlagConflict, "hook %s does not reach %s; it reaches %s", hook.Name, t, strings.Join(targets, ", "))
				}
			}
			if len(only) > 0 {
				targets = slices.DeleteFunc(targets, func(t string) bool { return !slices.Contains(only, t) })
			}
			root, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("get working directory: %w", err)
			}
			show := func(r hookTargetRun) { printHookTarget(cmd.OutOrStdout(), r) }
			if format == "json" {
				show = func(hookTargetRun) {}
			}
			notes := outputFor(cmd).Notes
			var runs []hookTargetRun
			if hookRuntime == "vscode" {
				runs, err = runClineVSCodeTaskStart(notes, cfg, hook, b.Hooks, root, in, show)
			} else {
				runs, err = runHookTargets(notes, cfg, hook, b.Hooks, targets, root, in, show)
			}
			err = codeHookRunFlagError(err)
			if err != nil {
				if format == "json" {
					runs = countHookRuns(runs, hookrun.Decision(expect), includeAssumed)
					if jerr := printHookRunJSON(cmd.OutOrStdout(), hook.Name, runs, err); jerr != nil {
						return errors.Join(err, jerr)
					}
				}
				return err
			}
			runs = countHookRuns(runs, hookrun.Decision(expect), includeAssumed)
			if format == "text" {
				printAssumedSummary(cmd.OutOrStdout(), runs, includeAssumed)
			}
			judged := judgeHookRuns(hook.Name, runs, hookrun.Decision(expect))
			if format == "json" {
				if err := printHookRunJSON(cmd.OutOrStdout(), hook.Name, runs, judged); err != nil {
					return err
				}
			}
			return judged
		},
	}
	cmd.Flags().StringSliceVarP(&only, "target", "t", nil, "Run only for these targets (default: every target the hook reaches)")
	cmd.Flags().StringVar(&hookRuntime, "runtime", "", "Model the VS Code TaskStart runtime (requires --target cline; default: SDK)")
	cmd.Flags().StringVar(&in.Edit, "edit", "", "Build a tool event that edits this path")
	cmd.Flags().StringVar(&in.Bash, "bash", "", "Build a tool event that runs this shell command")
	cmd.Flags().StringVar(&in.Prompt, "prompt", "", "Prompt text for a UserPromptSubmit event")
	cmd.Flags().StringVar(&payloadFile, "payload", "", "Send this JSON file to every target as the payload")
	cmd.Flags().StringVar(&expect, "expect", "", "Fail unless every target decides allow or block")
	cmd.Flags().StringVar(&format, "format", "text", "Output format: text or json")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Same as --format json")
	cmd.Flags().BoolVar(&includeAssumed, "include-assumed", false, "Count results that rest on an assumed shell, working directory, or timeout in --expect and the comparison")
	_ = cmd.RegisterFlagCompletionFunc("target", func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		return hookrun.Targets(), cobra.ShellCompDirectiveNoFileComp
	})
	_ = cmd.RegisterFlagCompletionFunc("expect", cobra.FixedCompletions([]string{"allow", "block"}, cobra.ShellCompDirectiveNoFileComp))
	_ = cmd.RegisterFlagCompletionFunc("format", cobra.FixedCompletions([]string{"text", "json"}, cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

func readHookRunPayload(cmd *cobra.Command, payloadFile string) ([]byte, error) {
	// Changed, not the value: --prompt "" is a prompt too.
	if cmd.Flags().Changed("edit") || cmd.Flags().Changed("bash") || cmd.Flags().Changed("prompt") {
		return nil, errs.Coded(errs.CodeFlagConflict, "--payload replaces --edit, --bash, and --prompt")
	}
	raw, err := os.ReadFile(payloadFile)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.EISDIR):
		// A --payload that names no file is a flag mistake;
		// a file it cannot read keeps its cause.
		return nil, errs.Coded(errs.CodeFlagConflict, "read --payload: %w", err)
	case err != nil:
		return nil, fmt.Errorf("read --payload: %w", err)
	}
	var event map[string]json.RawMessage
	if err := json.Unmarshal(raw, &event); err != nil || event == nil {
		return nil, errs.Coded(errs.CodeFlagConflict, "parse %s: want a JSON object", payloadFile)
	}
	return raw, nil
}

// noHookError names the hooks the project has, so a typo is easy to
// fix.
func noHookError(name string, hooks []spec.Entry) error {
	names := make([]string, 0, len(hooks))
	for _, h := range hooks {
		names = append(names, h.Name)
	}
	if len(names) == 0 {
		return fmt.Errorf("no hook named %s under hooks/", name)
	}
	slices.Sort(names)
	return fmt.Errorf("no hook named %s under hooks/; hooks: %s", name, strings.Join(slices.Compact(names), ", "))
}

func findHook(b spec.Bundle, name string) (spec.Entry, bool) {
	for _, h := range b.Hooks {
		if h.Name == name {
			return h, true
		}
	}
	return spec.Entry{}, false
}

// hookTargetRun is one target's combined decision. failed holds every
// timeout or error among its commands that the target documents, even
// when another one blocked. An async run is not judged: the target does
// not wait for its result.
type hookTargetRun struct {
	Target   string           `json:"target"`
	Decision hookrun.Decision `json:"decision"`
	Reason   string           `json:"reason,omitempty"`
	Event    string           `json:"event,omitempty"`
	Trigger  string           `json:"trigger,omitempty"`
	Async    bool             `json:"async"`
	Commands []hookCommandRun `json:"commands"`
	Notes    []string         `json:"notes"`
	Warnings []string         `json:"warnings"`
	// Assumptions are the contract items hook run filled in because the
	// target's docs leave them out.
	Assumptions []hookrun.Assumption `json:"assumptions"`
	// Counted is whether the result takes part in --expect and the
	// comparison.
	Counted bool `json:"counted"`
	failed  []hookrun.Decision
	// fireAndForget marks an event the target never waits on, whatever
	// the spec's async says.
	fireAndForget bool
	// disagreement is the warning for an uncounted result that differs
	// from the counted ones, printed after every target.
	disagreement string
	// uncounted is why the result is not counted even with
	// --include-assumed: the target does not document what it does with it.
	uncounted string
	// judged is whether failed fails the run. It holds for a counted
	// result, and for one left out only for uncounted, since one
	// command's unclear reply says nothing about another's timeout.
	judged bool
	// sharedScript marks a result run apart from the specs the target
	// runs it with, so none of it is judged.
	sharedScript bool
	// writtenNotRun marks a target the hook is written for that runs it
	// in no form, so the run fails --expect.
	writtenNotRun bool
}

type hookCommandRun struct {
	Command     string           `json:"command"`
	Decision    hookrun.Decision `json:"decision"`
	ExitCode    *int             `json:"exit_code"`
	ElapsedMS   int64            `json:"elapsed_ms"`
	TimedOut    bool             `json:"timed_out"`
	StartError  string           `json:"start_error,omitempty"`
	Stdout      string           `json:"stdout"`
	Stderr      string           `json:"stderr"`
	AddsContext bool             `json:"adds_context"`
	result      hookrun.Result
}

// runHookTargets runs hook on each target. hooks is every hook spec in
// the project, which a target that joins specs in one file needs.
func runHookTargets(notes *adapters.Notes, cfg *config.Config, source spec.Entry, hooks []spec.Entry, targets []string, root string, in hookrun.Input, show func(hookTargetRun)) ([]hookTargetRun, error) {
	// Every target's payload is built and checked before any handler
	// starts, so an input one target refuses runs nothing on the others.
	type prepared struct {
		run  hookTargetRun
		exec func(*hookTargetRun)
	}
	var queue []prepared
	add := func(r hookTargetRun) { queue = append(queue, prepared{run: r}) }
	// fail reports every target checked so far, in order, and the error
	// that stopped the run before any handler started. Each is reported
	// as not run, so none is counted: one that was ready to run, or that
	// a matcher or `if` skipped, gives the setup failure as its reason,
	// after the skip reason it had.
	fail := func(err error) ([]hookTargetRun, error) {
		runs := make([]hookTargetRun, 0, len(queue))
		for _, p := range queue {
			if p.run.Decision != notRun {
				reason := "not run: " + err.Error()
				if p.run.Reason != "" {
					reason = p.run.Reason + "; " + reason
				}
				p.run.Decision, p.run.Reason = notRun, reason
				p.run.Commands, p.run.Assumptions = []hookCommandRun{}, []hookrun.Assumption{}
			}
			show(p.run)
			runs = append(runs, p.run)
		}
		return runs, err
	}
	for _, target := range targets {
		run := hookTargetRun{Target: target, Decision: notRun, Commands: []hookCommandRun{}, Notes: []string{}, Warnings: []string{}, Assumptions: []hookrun.Assumption{}}
		if !hookrun.Supported(target) {
			run.Reason = fmt.Sprintf("hook run builds no %s payload", target)
			add(run)
			continue
		}
		hook, reason := source.NativeHook(target)
		hook = adapters.TargetHook(target, hook)
		if reason != "" {
			run.Reason = reason
			add(run)
			continue
		}
		event, matcher, reason := hookRunEvent(target, hook)
		if reason != "" {
			run.Reason = reason
			if target == "cursor" && cursor.DroppedHookEvent(hook) != "" {
				run.Notes = append(run.Notes, cursorDroppedHookNotes(cfg, source, event)...)
				// Cursor runs the Claude Code copy instead, if one exists.
				run.writtenNotRun = !adapters.CursorRunsClaudeCopy(cfg, source)
			}
			add(run)
			continue
		}
		handlers, err := adapters.HookHandlers(notes, cfg, target, hook, hooks...)
		if err != nil {
			return fail(adapters.TargetError(target, err))
		}
		if len(handlers) == 0 {
			run.Reason = "no command handler; hook run runs command hooks only"
			add(run)
			continue
		}
		payload, err := hookrun.Build(target, event, matcher, root, in)
		var unbuilt hookrun.Unbuilt
		if errors.As(err, &unbuilt) {
			run.Reason = unbuilt.Reason
			add(run)
			continue
		}
		// A flag mistake is no one target's fault; codeHookRunFlagError
		// codes it.
		if _, ok := errors.AsType[hookrun.FlagError](err); ok {
			return fail(err)
		}
		if err != nil {
			return fail(adapters.TargetError(target, err))
		}
		run.Event, run.Trigger, run.Decision = event, payload.Trigger, hookrun.Allow
		nativeMatcher := adapters.HookNativeMatcher(target, event, matcher)
		if target == "kiro" {
			if object := kiro.SessionMatcherJSON(hook); object != "" {
				nativeMatcher = object
			}
		}
		run.Warnings = append(run.Warnings, hookFileWarnings(cfg, target, hook.Name, event, nativeMatcher, root, handlers)...)
		if !payload.Fires {
			run.Reason = fmt.Sprintf("matcher %q does not match %s", matcher, payload.Trigger)
			add(run)
			continue
		}
		// A matcher that does not fire runs nothing, so it assumes nothing.
		assumptions, reason := hookAssumptions(target, handlers)
		if reason != "" {
			run.Decision, run.Reason = notRun, reason
			add(run)
			continue
		}
		run.Assumptions = assumptions
		// Claude Code and Qoder write the spec's `if` on every handler.
		if rule := handlers[0].If; (target == "claude" || target == "qoder") && rule != "" {
			matches, err := permrule.IfRuns(target, rule, event, payload.Body, root)
			if errors.As(err, &unbuilt) {
				run.Decision, run.Reason = notRun, unbuilt.Reason
				add(run)
				continue
			}
			if err != nil {
				return fail(adapters.TargetError(target, err))
			}
			if !matches {
				run.Reason = fmt.Sprintf("if %q does not match this %s call", rule, payload.Trigger)
				add(run)
				continue
			}
		}
		call := hookCall{cfg: cfg, target: target, event: event, root: root, payload: payload, meta: hook.Meta}
		queue = append(queue, prepared{run: run, exec: func(r *hookTargetRun) { r.runCommands(call, hook, hooks, matcher, handlers) }})
	}
	runs := make([]hookTargetRun, 0, len(queue))
	for _, p := range queue {
		if p.exec != nil {
			p.exec(&p.run)
		}
		show(p.run)
		runs = append(runs, p.run)
	}
	return runs, nil
}

// runCommands runs each command handler of hook and adds the results
// to run. hooks is every hook spec in the project.
func (run *hookTargetRun) runCommands(c hookCall, hook spec.Entry, hooks []spec.Entry, matcher string, handlers []hookrun.Handler) {
	run.Async, run.fireAndForget = hookRunsAsync(c.target, c.event, hook.Meta)
	if c.target == "cline" {
		// A portable match kind is a tool name check in the script.
		dropped := matcher
		if hook.FilteredTools(c.target) != nil {
			dropped = ""
		}
		run.Notes = append(run.Notes, hookrun.ClineRunNotes(c.event, dropped, specTimeout(hook.Meta), c.payload.Trigger)...)
		if reason := hookrun.ClineSharedScript(adapters.HookScriptSiblings(c.cfg, c.target, spec.Bundle{Hooks: hooks}.HooksFor(c.target), hook)); reason != "" && !run.Async {
			run.uncounted, run.sharedScript = reason, true
			run.Notes = append(run.Notes, "not counted: "+reason)
		}
	}
	var crushResults []hookrun.Result
	if c.target == "crush" {
		handlers = hookrun.CrushDedupe(handlers)
		env := hookRunEnv(c.target, c.root, hookEnvContext{}, hookrun.Handler{})
		crushResults = hookrun.RunCrushHooks(handlers, c.root, hookrun.CrushEnv(env, c.root, c.payload.Body), c.payload.Body, hookTimeout(c.target, hook.Meta), runtime.GOOS)
	}
	for i, h := range handlers {
		var precomputed *hookrun.Result
		if crushResults != nil {
			precomputed = &crushResults[i]
		}
		run.runHandler(c, h, precomputed)
	}
	if c.target == "copilot" {
		copilotMergeDecision(run, c.event)
	}
	if adapters.JudgesHooks(c.target) {
		if reason := adapters.AcceptsHook(c.target, hook.Meta); reason != "" {
			run.Notes = append(run.Notes, reason)
		}
	}
}

// hookRunEvent is the event and matcher hook runs for target, or why it
// runs none.
func hookRunEvent(target string, hook spec.Entry) (event, matcher, reason string) {
	event, _ = hook.Meta["event"].(string)
	matcher, _ = hook.Meta["matcher"].(string)
	_, known := hookEventsByTarget[target][event]
	switch target {
	case "crush":
		if canonical := crush.CanonicalHookEvent(event); canonical != "" {
			event = canonical
		}
		_, known = hookEventsByTarget[target][event]
		if known && event != "PreToolUse" {
			return event, matcher, "hook run builds only Crush's PreToolUse payload"
		}
	case "augment":
		if !known && event == "UserPromptSubmit" {
			return event, matcher, augment.UserPromptSubmitHint
		}
	}
	if !known {
		return event, matcher, fmt.Sprintf("%s has no %s event", target, event)
	}
	return event, matcher, ""
}

// cursorDroppedHookNotes says that sync leaves source out of Cursor's
// hooks file, since Cursor has no event of that name, and whether Cursor
// still runs its Claude Code copy.
func cursorDroppedHookNotes(cfg *config.Config, source spec.Entry, event string) []string {
	file := filepath.ToSlash(adapters.HookFile(cfg, "cursor", source.Name, event))
	notes := []string{fmt.Sprintf("sync leaves this hook out of %s, since Cursor has no %s event; use on: with a portable event, or set x-cursor.event", file, event)}
	if adapters.CursorRunsClaudeCopy(cfg, source) {
		notes = append(notes, cursor.ClaudeCopyNote+"; hook run does not run that copy")
	}
	return notes
}

// hookRunsAsync reports whether target runs the hook without waiting,
// and whether it never waits on event, whatever the spec's async says.
func hookRunsAsync(target, event string, meta map[string]any) (async, fireAndForget bool) {
	if hookrun.FireAndForget(target, event) {
		return true, true
	}
	if target == "codex" && event == "SessionEnd" {
		return false, false
	}
	if target == "qoder" && event == "QueryEnd" {
		return metaTrue(meta["asyncRewake"]), false
	}
	return hookRunAsync(target, meta), false
}

// hookCall is one target's run of a hook, shared by each of its
// commands.
type hookCall struct {
	cfg     *config.Config
	target  string
	event   string
	root    string
	payload hookrun.Payload
	meta    map[string]any
}

// runHandler runs one command of the hook and adds its result to run.
// precomputed is the command's result when the target runs every
// command together, as Crush does.
func (run *hookTargetRun) runHandler(c hookCall, h hookrun.Handler, precomputed *hookrun.Result) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = hookTimeout(c.target, c.meta)
	}
	specTimeout := timeout
	timeout = hookrun.CommandTimeout(c.target, c.event, timeout)
	if note := hookrun.TimeoutNote(c.target, c.event, specTimeout); note != "" {
		run.Notes = append(run.Notes, note)
	}
	shown := shownHookCommand(h)
	h.Command = hookrun.ExpandCommand(c.target, runtime.GOOS, h.Command, c.root)
	env := hookRunEnv(c.target, c.root, hookEnvContext{event: c.event, tool: hookrun.PayloadTool(c.payload.Body), prompt: hookrun.PayloadPrompt(c.payload.Body), pluginRoot: adapters.HookPluginRoot(c.cfg, c.target)}, h)
	var unmodeled string
	dir := c.root
	switch c.target {
	case "augment":
		h, unmodeled = hookrun.AugmentExpand(h, env)
	case "copilot":
		dir = hookrun.CopilotDir(c.root, h)
		h = hookrun.CopilotExec(c.root, h)
	}
	var r hookrun.Result
	if precomputed != nil {
		r = *precomputed
		run.Assumptions = mergeAssumptions(run.Assumptions, hookrun.CrushAssumptions(r))
	} else {
		r = hookrun.Run(hookrun.Argv(c.target, runtime.GOOS, h), dir, env, c.payload.Body, timeout)
	}
	d, notes, failed := hookrun.AdjustDecision(c.target, c.event, c.payload.Body, hookrun.DecideHandler(c.target, c.event, h, r), r)
	run.Notes = append(run.Notes, notes...)
	// uncounted is why this command's result is not counted, "" when the
	// target documents it.
	notes, uncounted := hookrun.ResultNotes(c.target, c.event, r)
	if uncounted == "" {
		uncounted = unmodeled
	}
	run.Notes = append(run.Notes, notes...)
	if uncounted != "" && run.uncounted == "" {
		run.uncounted = uncounted
		run.Notes = append(run.Notes, "not counted: "+uncounted)
	}
	run.Commands = append(run.Commands, newHookCommandRun(shown, d, r, (c.target != "openhands" || !run.Async) && hookrun.AddsContext(c.target, c.event, r)))
	run.Decision = strongerDecision(run.Decision, d)
	if (d == hookrun.Timeout || d == hookrun.Error) && uncounted == "" {
		run.failed = append(run.failed, d)
	}
	if failed {
		run.failed = append(run.failed, hookrun.Error)
	}
}

func newHookCommandRun(command string, d hookrun.Decision, r hookrun.Result, addsContext bool) hookCommandRun {
	c := hookCommandRun{
		Command: command, Decision: d, ElapsedMS: r.Elapsed.Milliseconds(), TimedOut: r.TimedOut,
		Stdout: r.Stdout, Stderr: r.Stderr, AddsContext: addsContext, result: r,
	}
	switch {
	case r.StartErr != nil:
		c.StartError = r.StartErr.Error()
	case !r.TimedOut:
		exit := r.Exit
		c.ExitCode = &exit
	}
	return c
}

// shownHookCommand is the command the target starts on this platform,
// as the native file spells it.
func shownHookCommand(h hookrun.Handler) string {
	command := h.Command
	if runtime.GOOS == "windows" && h.CommandWindows != "" {
		command = h.CommandWindows
	}
	return strings.Join(append([]string{command}, h.Args...), " ")
}

// hookFileWarnings names each handler the synced native file of target
// does not run, so a run that passes cannot hide a stale file.
func hookFileWarnings(cfg *config.Config, target, name, event, matcher, root string, handlers []hookrun.Handler) []string {
	file := adapters.HookFile(cfg, target, name, event)
	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	shown := filepath.ToSlash(file)
	body, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{shown + " does not exist; run agnostic-ai sync"}
	}
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", shown, err)}
	}
	covers := func(native, spec string) bool { return adapters.HookMatcherCovers(target, native, spec) }
	drift, err := hookrun.Drift(target, body, event, matcher, runtime.GOOS, handlers, covers)
	if err != nil {
		return []string{fmt.Sprintf("%s: parse: %v", shown, err)}
	}
	var warnings []string
	for _, d := range drift {
		warnings = append(warnings, fmt.Sprintf("%s %s; run agnostic-ai sync", shown, d.Reason))
	}
	return warnings
}

// copilotMergeDecision decides a Copilot permissionRequest from its
// merged output instead of the strongest command, since a later hook's
// behavior overrides an earlier one's.
func copilotMergeDecision(run *hookTargetRun, event string) {
	results := make([]hookrun.Result, 0, len(run.Commands))
	for _, c := range run.Commands {
		results = append(results, c.result)
	}
	blocks, ok := hookrun.CopilotMergedBlocks(event, results)
	if !ok || len(results) == 0 {
		return
	}
	run.Decision = hookrun.Allow
	for _, c := range run.Commands {
		if c.Decision != hookrun.Block {
			run.Decision = strongerDecision(run.Decision, c.Decision)
		}
	}
	if blocks {
		run.Decision = hookrun.Block
	}
}

// strongerDecision combines the handlers of one event: any block stops
// the event, and a timeout or error outranks a plain allow.
func strongerDecision(a, b hookrun.Decision) hookrun.Decision {
	rank := map[hookrun.Decision]int{hookrun.Allow: 0, hookrun.Error: 1, hookrun.Timeout: 2, hookrun.Block: 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// hookAssumptions merges what hook run assumes for each handler, or
// returns why one handler cannot run.
func hookAssumptions(target string, handlers []hookrun.Handler) ([]hookrun.Assumption, string) {
	out := []hookrun.Assumption{}
	for _, h := range handlers {
		assumed, reason := hookrun.Assumptions(target, runtime.GOOS, h)
		if reason != "" {
			return nil, reason
		}
		out = mergeAssumptions(out, assumed)
	}
	return out, ""
}

// mergeAssumptions adds each assumption whose item out does not list yet.
func mergeAssumptions(out, more []hookrun.Assumption) []hookrun.Assumption {
	for _, a := range more {
		if !slices.ContainsFunc(out, func(b hookrun.Assumption) bool { return b.Item == a.Item }) {
			out = append(out, a)
		}
	}
	return out
}

func assumedItems(run hookTargetRun) string {
	items := make([]string, 0, len(run.Assumptions))
	for _, a := range run.Assumptions {
		items = append(items, a.Item)
	}
	return strings.Join(items, ", ")
}

// countHookRuns marks which results take part in --expect and the
// comparison, and warns on each result left out that disagrees with
// them, so a skipped check is never silent.
func countHookRuns(runs []hookTargetRun, expect hookrun.Decision, includeAssumed bool) []hookTargetRun {
	reference := expect
	for i := range runs {
		r := &runs[i]
		r.judged = r.Decision != notRun && !r.Async && !r.sharedScript && (len(r.Assumptions) == 0 || includeAssumed)
		r.Counted = r.judged && r.uncounted == ""
		if r.Counted && reference == "" {
			reference = r.Decision
		}
	}
	for i := range runs {
		r := &runs[i]
		if r.Counted || r.Decision == notRun || r.Async || r.uncounted != "" || len(r.Assumptions) == 0 || reference == "" || r.Decision == reference {
			continue
		}
		r.disagreement = fmt.Sprintf("assumed result %s differs from %s and is not counted; pass --include-assumed to count it", r.Decision, reference)
		r.Warnings = append(r.Warnings, r.disagreement)
	}
	return runs
}

// printAssumedSummary counts the results that rested on assumptions, and
// repeats each disagreement, so CI logs show the reduced coverage.
func printAssumedSummary(w io.Writer, runs []hookTargetRun, includeAssumed bool) {
	checked, assumed, uncounted := 0, 0, 0
	for _, r := range runs {
		if r.Decision == notRun || r.Async {
			continue
		}
		if len(r.Assumptions) > 0 {
			assumed++
		}
		if r.Counted {
			checked++
		}
		if r.uncounted != "" {
			uncounted++
		}
	}
	if assumed == 0 {
		return
	}
	for _, r := range runs {
		if r.disagreement != "" {
			_, _ = fmt.Fprintf(w, "%s: warning: %s\n", r.Target, r.disagreement)
		}
	}
	state := "not counted; --include-assumed to count"
	if includeAssumed {
		state = "counted"
	}
	switch {
	case uncounted == 1:
		state += "; 1 result not counted, see its note"
	case uncounted > 1:
		state += fmt.Sprintf("; %d results not counted, see their notes", uncounted)
	}
	_, _ = fmt.Fprintf(w, "\n%d checked, %d assumed (%s)\n", checked, assumed, state)
}

func printHookTarget(w io.Writer, run hookTargetRun) {
	switch {
	case run.Decision == notRun:
		_, _ = fmt.Fprintf(w, "%s: not run (%s)\n", run.Target, run.Reason)
	case run.Reason != "":
		_, _ = fmt.Fprintf(w, "%s: allow (not run: %s)\n", run.Target, run.Reason)
	}
	for _, c := range run.Commands {
		d := c.Decision
		if run.Async {
			d = "not judged"
		}
		printHookRun(w, run.Target, run.Event, run.Trigger, c, d, assumedItems(run))
		switch {
		case run.fireAndForget:
			_, _ = fmt.Fprintf(w, "  note: %s runs %s fire-and-forget; it does not wait for the result\n", run.Target, run.Event)
		case run.Async:
			_, _ = fmt.Fprintf(w, "  note: async hook; %s does not wait for its result\n", run.Target)
		}
	}
	for _, a := range run.Assumptions {
		_, _ = fmt.Fprintf(w, "  assumed %s: %s (%s)\n", a.Item, a.Value, a.Reason)
	}
	if docs := hookrun.ContractDocs(run.Target); docs != "" && len(run.Assumptions) > 0 {
		_, _ = fmt.Fprintf(w, "  docs: %s\n", docs)
	}
	for _, note := range run.Notes {
		_, _ = fmt.Fprintf(w, "  note: %s\n", note)
	}
	for _, warning := range run.Warnings {
		_, _ = fmt.Fprintf(w, "  warning: %s\n", warning)
	}
}

func printHookRun(w io.Writer, target, event, trigger string, c hookCommandRun, d hookrun.Decision, assumed string) {
	r := c.result
	elapsed := r.Elapsed.Round(time.Millisecond)
	suffix := ""
	if assumed != "" {
		suffix = " (assumed: " + assumed + ")"
	}
	switch {
	case r.TimedOut:
		_, _ = fmt.Fprintf(w, "%s: %s (after %s)%s\n", target, d, elapsed, suffix)
	case r.StartErr != nil:
		_, _ = fmt.Fprintf(w, "%s: %s (did not start: %v)%s\n", target, d, r.StartErr, suffix)
	default:
		_, _ = fmt.Fprintf(w, "%s: %s (exit %d, %s)%s\n", target, d, r.Exit, elapsed, suffix)
	}
	_, _ = fmt.Fprintf(w, "  event: %s (%s)\n", event, trigger)
	_, _ = fmt.Fprintf(w, "  command: %s\n", c.Command)
	for _, stream := range []struct{ name, text string }{{"stdout", r.Stdout}, {"stderr", r.Stderr}} {
		if text := strings.TrimSpace(stream.text); text != "" {
			_, _ = fmt.Fprintf(w, "  %s: %s\n", stream.name, strings.ReplaceAll(text, "\n", "\n          "))
		}
	}
	if c.AddsContext {
		_, _ = fmt.Fprintf(w, "  context: %s adds the output to the session\n", target)
	}
}

// printHookRunJSON prints every target's result and the reason the run
// fails, when it does.
func printHookRunJSON(w io.Writer, name string, runs []hookTargetRun, failure error) error {
	report := struct {
		Hook    string          `json:"hook"`
		Targets []hookTargetRun `json:"targets"`
		Error   string          `json:"error,omitempty"`
	}{Hook: name, Targets: runs}
	if report.Targets == nil {
		report.Targets = []hookTargetRun{}
	}
	if failure != nil {
		report.Error = failure.Error()
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(report)
}

// sessionEnvKeys are the variables a target session sets for its hooks.
// They are dropped first, so a run from inside one session does not hand
// them to another target.
var sessionEnvKeys = []string{
	adapters.HookTargetEnv, claudeProjectDirEnv, "GEMINI_PROJECT_DIR", "GEMINI_CWD", "GEMINI_SESSION_ID", "GEMINI_PLANS_DIR",
	"TRAE_PROJECT_DIR", "OPENHANDS_PROJECT_DIR", "OPENHANDS_SESSION_ID", "OPENHANDS_EVENT_TYPE", "OPENHANDS_TOOL_NAME",
	"PLUGIN_ROOT", "CURSOR_PROJECT_DIR", "CURSOR_VERSION", "CURSOR_USER_EMAIL", "CURSOR_TRANSCRIPT_PATH", "CURSOR_CODE_REMOTE", "FACTORY_PROJECT_DIR", "AUGMENT_PROJECT_DIR", "AUGMENT_CONVERSATION_ID", "AUGMENT_HOOK_EVENT", "AUGMENT_TOOL_NAME",
	"QODER_PROJECT_DIR", "QODER_PLUGIN_ROOT", "QODER_PLUGIN_DATA", "DEVIN_PROJECT_DIR",
	"USER_PROMPT",
	"CRUSH_EVENT", "CRUSH_TOOL_NAME", "CRUSH_SESSION_ID", "CRUSH_CWD", "CRUSH_PROJECT_DIR", "CRUSH_TOOL_INPUT_COMMAND", "CRUSH_TOOL_INPUT_FILE_PATH",
}

// asyncHookTargets run an `async: true` hook in the background, so its
// result blocks nothing: Claude Code, Codex, OpenHands, and Qoder.
var asyncHookTargets = []string{"claude", "codex", "openhands", "qoder"}

// hookEnvContext is what a target's hook env names about the event.
type hookEnvContext struct {
	event, tool, prompt, pluginRoot string
}

// hookRunEnv is the environment target gives handler h.
func hookRunEnv(target, root string, ctx hookEnvContext, h hookrun.Handler) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return slices.ContainsFunc(sessionEnvKeys, func(k string) bool { return strings.EqualFold(k, key) })
	})
	switch target {
	case "codebuddy":
		env = append(env, "CODEBUDDY_PROJECT_DIR="+root)
	case "claude":
		env = append(env, adapters.HookTargetEnv+"=claude", claudeProjectDirEnv+"="+root)
	case "gemini":
		// hookRunner.ts sets these, then spreads the handler's env over them.
		env = append(env, "GEMINI_PROJECT_DIR="+root, "GEMINI_CWD="+root,
			"GEMINI_SESSION_ID="+hookrun.SessionID, claudeProjectDirEnv+"="+root)
	case "trae":
		env = append(env, "TRAE_PROJECT_DIR="+root, claudeProjectDirEnv+"="+root)
	case "openhands":
		// executor.py sets these on every command hook.
		env = append(env, "OPENHANDS_PROJECT_DIR="+root, "OPENHANDS_SESSION_ID="+hookrun.SessionID, "OPENHANDS_EVENT_TYPE="+ctx.event)
		if ctx.tool != "" {
			env = append(env, "OPENHANDS_TOOL_NAME="+ctx.tool)
		}
	case "goose":
		env = append(env, "PLUGIN_ROOT="+filepath.Join(root, filepath.FromSlash(ctx.pluginRoot)))
	case "cursor":
		// The sessionStart entry sync adds sets AGNOSTIC_AI_TARGET for
		// every later hook in the session.
		env = append(env, "CURSOR_PROJECT_DIR="+root, "CURSOR_VERSION=", claudeProjectDirEnv+"="+root, adapters.HookTargetEnv+"=cursor")
	case "factory":
		env = append(env, "FACTORY_PROJECT_DIR="+root)
	case "qoder":
		env = append(env, "QODER_PROJECT_DIR="+root)
	case "kiro":
		if ctx.event == "UserPromptSubmit" {
			env = append(env, "USER_PROMPT="+ctx.prompt)
		}
	case "windsurf":
		env = append(env, "DEVIN_PROJECT_DIR="+root)
	case "augment":
		env = append(env, "AUGMENT_PROJECT_DIR="+root, "AUGMENT_CONVERSATION_ID="+hookrun.SessionID, "AUGMENT_HOOK_EVENT="+ctx.event)
		if ctx.tool != "" {
			env = append(env, "AUGMENT_TOOL_NAME="+ctx.tool)
		}
	}
	keys := slices.Sorted(maps.Keys(h.Env))
	for _, k := range keys {
		env = append(env, k+"="+h.Env[k])
	}
	return env
}

// hookRunAsync reports whether target runs the hook in the background,
// so its exit code blocks nothing: `async` on the asyncHookTargets, and
// `asyncRewake` on Claude Code and Qoder, which both document it as
// running "in the background" and waking the model on exit 2. Gemini CLI
// has no async hooks; sync writes none there.
func hookRunAsync(target string, meta map[string]any) bool {
	if !slices.Contains(asyncHookTargets, target) {
		return false
	}
	return metaTrue(meta["async"]) || (target == "claude" || target == "qoder") && metaTrue(meta["asyncRewake"])
}

func metaTrue(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case string:
		return v == "true"
	}
	return false
}

func hookTimeout(target string, meta map[string]any) time.Duration {
	event, _ := meta["event"].(string)
	timeout := specTimeout(meta)
	// Sync drops the spec's timeout on Cline, which uses its own.
	if target == "cline" {
		timeout = 0
	}
	return hookrun.CommandTimeout(target, event, timeout)
}

// specTimeout is the spec's own timeout, zero when it sets none.
func specTimeout(meta map[string]any) time.Duration {
	var seconds int
	switch v := meta["timeout"].(type) {
	case int:
		seconds = v
	case int64:
		seconds = int(v)
	case float64:
		seconds = int(v)
	}
	return time.Duration(max(seconds, 0)) * time.Second
}

// judgeHookRuns fails when no target ran the hook, on a command that
// timed out or errored where the result is judged, on a decision other
// than expect, and on targets that disagree.
func judgeHookRuns(name string, runs []hookTargetRun, expect hookrun.Decision) error {
	var notRunReasons, writtenNotRun []string
	for _, r := range runs {
		if r.Decision == notRun && r.Reason != "" {
			notRunReasons = append(notRunReasons, r.Target+": "+r.Reason)
		}
		if r.writtenNotRun {
			writtenNotRun = append(writtenNotRun, r.Target+" not run ("+r.Reason+")")
		}
	}
	runs = slices.DeleteFunc(slices.Clone(runs), func(r hookTargetRun) bool { return r.Decision == notRun })
	if len(runs) == 0 {
		if len(notRunReasons) > 0 {
			return fmt.Errorf("hook %s ran on no target (%s)", name, strings.Join(notRunReasons, "; "))
		}
		return fmt.Errorf("hook %s reaches no target hook run builds payloads for (%s)", name, strings.Join(hookrun.Targets(), ", "))
	}
	var timedOut, errored []string
	for _, r := range runs {
		if !r.judged {
			continue
		}
		if slices.Contains(r.failed, hookrun.Timeout) {
			timedOut = append(timedOut, r.Target)
		}
		if slices.Contains(r.failed, hookrun.Error) {
			errored = append(errored, r.Target)
		}
	}
	if len(timedOut) > 0 {
		return fmt.Errorf("hook %s timed out on %s", name, strings.Join(timedOut, ", "))
	}
	if len(errored) > 0 {
		return fmt.Errorf("hook %s failed on %s", name, strings.Join(errored, ", "))
	}
	var assumedOnly, uncounted []string
	for _, r := range runs {
		switch {
		case r.Async || r.Counted:
		case r.uncounted != "":
			uncounted = append(uncounted, r.Target+": "+r.uncounted)
		case len(r.Assumptions) > 0:
			assumedOnly = append(assumedOnly, r.Target+": "+string(r.Decision))
		}
	}
	runs = slices.DeleteFunc(runs, func(r hookTargetRun) bool { return r.Async || !r.Counted })
	if len(runs) == 0 && len(assumedOnly) > 0 && expect != "" {
		return fmt.Errorf("hook %s: --expect checks nothing, since it ran only where hook run assumes part of the contract (%s); pass --include-assumed to count it", name, strings.Join(assumedOnly, ", "))
	}
	if len(runs) == 0 && len(uncounted) > 0 && expect != "" {
		return fmt.Errorf("hook %s: --expect checks nothing, since no result it got can be counted (%s)", name, strings.Join(uncounted, "; "))
	}
	var summary []string
	for _, r := range runs {
		summary = append(summary, r.Target+" "+string(r.Decision))
	}
	if expect != "" && len(writtenNotRun) > 0 {
		return fmt.Errorf("hook %s: expected %s, got %s", name, expect, strings.Join(append(summary, writtenNotRun...), ", "))
	}
	if len(runs) == 0 {
		return nil
	}
	if expect != "" {
		for _, r := range runs {
			if r.Decision != expect {
				return fmt.Errorf("hook %s: expected %s, got %s", name, expect, strings.Join(summary, ", "))
			}
		}
	}
	for _, r := range runs[1:] {
		if r.Decision != runs[0].Decision {
			return fmt.Errorf("hook %s: targets decide differently: %s", name, strings.Join(summary, ", "))
		}
	}
	return nil
}

// codeHookRunFlagError gives a flag mistake a hook run met, on any
// runtime, the flag error code: a FlagError, or an InputError that names
// the target or runtime it came from. Any other error stays as it is.
func codeHookRunFlagError(err error) error {
	if err == nil || errs.CodeOf(err) != "" {
		return err
	}
	_, isFlag := errors.AsType[hookrun.FlagError](err)
	_, isInput := errors.AsType[hookrun.InputError](err)
	if isFlag || isInput {
		return errs.Coded(errs.CodeFlagConflict, "%w", err)
	}
	return err
}
