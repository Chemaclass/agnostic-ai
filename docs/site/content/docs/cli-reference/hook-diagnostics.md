+++
title = "Test hook behavior"
description = "Run sample hook events and understand diagnostic results and runtime limits."
weight = 55

[extra]
nav_title = "Test hooks"
group = "Reference"
+++

# Test hook behavior

## Test a hook {#hook-run}

`agnostic-ai hook run <hook>` tests a hook spec using each tool's behavior. Use it before a session to find differences, such as a hook that blocks on Claude Code but does nothing on Codex:

```text
$ agnostic-ai hook run protect-files --edit .github/workflows/tests.yml
claude: block (exit 2, 12ms)
  event: PreToolUse (Write)
  command: .claude/hooks/protect-files.sh
  stderr: Blocked: .github/workflows/tests.yml is protected.
codex: allow (exit 0, 9ms)
  event: PreToolUse (apply_patch)
  command: export AGNOSTIC_AI_TARGET=codex; .codex/hooks/protect-files.sh
hook protect-files: targets decide differently: claude block, codex allow
```

For each configured tool the hook reaches, `hook run` executes every command sync wrote. It runs from the project root, or from the handler's `cwd` on Copilot.

### Build sample event data {#event-data-replies}

`--edit <path>` and `--bash <command>` build a `PreToolUse` or `PostToolUse` tool call (`BeforeTool` or `AfterTool` on Gemini). `--prompt <text>` builds `UserPromptSubmit` (`BeforeAgent` on Gemini). `SessionStart` takes its `source` from the matcher, or `startup` when the matcher is empty. `--payload <file>` sends a JSON file as is, for any event. A file that does not hold one JSON object fails before any hook runs.

A tool whose matcher, event, or timeout does not fit reports `allow` with the reason, and is not run.

{% <details summary="Matchers, unsupported events, timeouts, background hooks, and stale files"> %}

### Apply matchers {#matcher-replies}

When the matcher does not match the tool or source, that tool reports `allow` and why, since it would not run the hook. A `--payload` tool call matches its `tool_name` by the tool's own rules, including Codex's `Edit` and `Write` aliases for `apply_patch`. Cursor, Goose, Copilot, and Kiro match the field their docs name for the event, such as the command, file path, or prompt text.

### Skip unsupported events {#missing-event-replies}

A tool without the hook's event, such as Codex for `Notification`, is not run. Sync leaves a hook out of `.cursor/hooks.json` when Cursor has no event of that name, such as `PreToolUse`. The Cursor line then carries a `note` that says so, and a second one when Cursor runs the Claude Code copy from `.claude/settings.json` instead. `hook run` does not run that copy. With no Claude Code copy, because `claude` is not a target or the hook excludes it, such a Cursor line fails `--expect`; add `target-exclude: cursor` or a portable `on:` event.

### Use the configured timeout {#timeout-replies}

The command uses the timeout sync writes, or the tool's default in the table below. Codex `SessionEnd` and `Interrupt` default to one second and cap an explicit timeout at three seconds, matching the native loader.

### Report background hooks {#async-replies}

Codex runs `SessionEnd` synchronously even when its spec sets `async: true`. The diagnostic counts its failures. Other events retain their native execution mode.

An `async: true` hook, or `asyncRewake: true` on Claude Code and Qoder, runs and prints its output, but the tool does not wait for it. Its result is `not judged` and stays out of `--expect` and the comparison. The same holds for Cursor `sessionStart` and `sessionEnd`, Copilot `notification`, and Cline hooks on any event but `PreToolUse` and `PostToolUse`. A Qoder `async: true` `QueryEnd` hook is the exception: Qoder runs background hooks with the others and shares the request-end timeout, so `hook run` judges it as usual. `asyncRewake: true` on `QueryEnd` stays `not judged`.

### Stop leftover background commands {#background-commands-replies}

On macOS and Linux, a command the hook leaves running is killed once the hook exits. On Windows, `hook run` stops leftover subprocesses for command hooks outside Crush’s embedded shell when the hook exits or times out.

### Find stale generated hook files {#stale-tool-file-replies}

Commands come from the spec, so a command that calls a hook script needs a `sync` first to copy the script. A `warning` names the synced file when it is missing, when no handler under the event runs the spec's command, or when that handler's group matcher, timeout, or (on Gemini) `env` differs from the spec. It also compares `failClosed` on Claude Code, Cursor, and Factory, `cwd` on Copilot, and `confirm` on Kiro. An `env` warning names keys, never values. A warning does not fail the run; `sync` clears it. The file is the one each [tool page](@/docs/targets/_index.md) lists, or the path `outputs` sets.

{% </details> %}

<details>
<summary>Environment variables per tool</summary>

`hook run` clears these variables from the calling shell's environment, then sets them for each tool. Other variables pass through.

| Target | Variables set |
|--------|---------------|
| Claude Code | `AGNOSTIC_AI_TARGET=claude`, `CLAUDE_PROJECT_DIR` |
| Codex | none; its command sets the target itself |
| Gemini | `GEMINI_PROJECT_DIR`, `GEMINI_CWD`, `GEMINI_SESSION_ID`, `CLAUDE_PROJECT_DIR`, then the handler's `env`, which holds `AGNOSTIC_AI_TARGET=gemini` |
| Trae | `TRAE_PROJECT_DIR`, `CLAUDE_PROJECT_DIR` |
| OpenHands | `OPENHANDS_PROJECT_DIR`, `OPENHANDS_SESSION_ID`, `OPENHANDS_EVENT_TYPE`, `OPENHANDS_TOOL_NAME` |
| Goose | `PLUGIN_ROOT`, with `AGNOSTIC_AI_TARGET=goose` from its command |
| Augment | `AUGMENT_PROJECT_DIR`, `AUGMENT_CONVERSATION_ID`, `AUGMENT_HOOK_EVENT`, `AUGMENT_TOOL_NAME` |
| Cursor | `CURSOR_PROJECT_DIR`, `CURSOR_VERSION` (empty), `CLAUDE_PROJECT_DIR`, and `AGNOSTIC_AI_TARGET=cursor`, which the `sessionStart` entry that sync adds sets for later hooks |
| Crush | `CRUSH=1`, `AGENT=crush`, `AI_AGENT=crush`, `CRUSH_EVENT`, `CRUSH_TOOL_NAME`, `CRUSH_SESSION_ID`, `CRUSH_CWD`, `CRUSH_PROJECT_DIR`, `CLAUDE_PROJECT_DIR`, `CRUSH_TOOL_INPUT_COMMAND` or `CRUSH_TOOL_INPUT_FILE_PATH` when the tool input has one, and editor and pager variables that keep anything from waiting for a terminal; `AGNOSTIC_AI_TARGET=crush` comes from its command |
| Copilot | the handler's `env`, which holds `AGNOSTIC_AI_TARGET=copilot`. Copilot is not run when a value holds `$`. |
| Factory | `FACTORY_PROJECT_DIR` |
| Qoder | `QODER_PROJECT_DIR`, then the handler's `env`, which holds `AGNOSTIC_AI_TARGET=qoder` |
| Antigravity | none |
| Cline | none; the script exports `AGNOSTIC_AI_TARGET=cline` |
| Kiro | `USER_PROMPT` on `UserPromptSubmit` |
| Windsurf | `DEVIN_PROJECT_DIR` |

</details>

<details>
<summary>Shell and default timeout per tool</summary>

"Script path only" and "assumed" cells are [assumed results](@/docs/cli-reference/hook-diagnostics.md#assumed-results).

| Target | Shell | Default timeout |
|--------|-------|-----------------|
| Claude Code | `bash -c`, on Windows with Git Bash (`CLAUDE_CODE_GIT_BASH_PATH`, else the Git install that holds `git.exe`), or PowerShell when there is none and the spec sets no `shell`; exec-form `args` with no shell; `shell: powershell` with PowerShell | 600 seconds, except 30 on `UserPromptSubmit`, `PreModelSwitch`, and `PostModelSwitch`, and 10 on `MessageDisplay` |
| Codex | `sh -c`; on Windows, `commandWindows` with `powershell.exe -Command` | 600 seconds; `SessionEnd` and `Interrupt`: 1 second, maximum 3 |
| Gemini | `bash -c`, or Windows PowerShell on Windows, after Gemini replaces `$GEMINI_PROJECT_DIR`, `$GEMINI_CWD`, `$GEMINI_SESSION_ID`, and `$CLAUDE_PROJECT_DIR` with the quoted root | 60 seconds |
| Trae | `bash -c`, or PowerShell on Windows | 30 seconds |
| OpenHands | `/bin/sh -c`, or `cmd.exe /d /s /c` on Windows | 60 seconds |
| Goose | `sh -c` on every platform | 30 seconds |
| Augment | A command with `args` runs with no shell; on Windows a `.sh`, `.ps1`, `.cmd`, or `.bat` script runs through `bash.exe`, `powershell.exe -File`, or `cmd.exe`. As Auggie does, `${VAR}` and `${VAR:-default}` in the command and every argument are first replaced from the hook's environment; an unset variable with no default stays as written, and `\${` is a literal `${`. Another `${...}` form, a default on a set but empty variable, or a reference to a variable Auggie sets for the hook runs but is not counted. A command without `args` runs with `/bin/sh -c`, or with `cmd.exe` on Windows. | 60 seconds |
| Cursor | Script path only | Assumed 30 seconds |
| Crush | Crush's embedded POSIX shell, on every platform. A path starting with `./`, `../`, or `/` runs through its shebang interpreter, or with no shebang as shell source. A path without that prefix, such as `hooks/guard.sh`, starts as a program; on macOS and Linux one without a shebang then fails with exit 1. | 30 seconds |
| Copilot | Exec-form `args` with no shell. A `command` is script path only. | 30 seconds |
| Factory | Script path only, where `"$FACTORY_PROJECT_DIR"` counts as a plain word | 60 seconds |
| Qoder | Exec-form `args` with no shell; `shell: bash` with `bash -c` on macOS and Linux. Without `shell`, script path only, where `"$QODER_PROJECT_DIR"` or `"${QODER_PROJECT_DIR}"` counts as a plain word. `shell: powershell`, exec form with a `$` in `command` or `args`, and a shell-form command on Windows are not run. | 600 seconds; `QueryEnd` 5 seconds, and `hook run` stops it at 15, Qoder's documented maximum |
| Antigravity | `sh -c` on macOS and Linux, `cmd.exe /d /s /c` on Windows, as the hooks page documents | 30 seconds |
| Cline | `bash`, running the event script sync writes. Not run on Windows. | 120 seconds on `PreToolUse` and `PostToolUse`; sync drops `timeout` |
| Kiro | Script path only | 60 seconds, and assumed 60 for `timeout: 0` |
| Windsurf | Script path only | Assumed 30 seconds |

</details>

<details>
<summary>Claude Code `if` rules</summary>

A handler's `if` permission rule decides whether it runs, as in Claude Code. It applies only on `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PermissionRequest`, and `PermissionDenied`. See the [`if` field](https://code.claude.com/docs/en/hooks) and [permission rule syntax](https://code.claude.com/docs/en/permissions#permission-rule-syntax).

- A `Bash(...)` rule follows the hook matcher of Claude Code 2.1.328, read from its installed binary. The command is split into commands at `&&`, `||`, `;`, `|`, `&`, and newlines, and inside `( )`, `if`, `while`, `until`, and `for` bodies and after `!`. Each command is read as its words with quotes, redirections, and leading `VAR=value` assignments removed, so `"git" push 2>&1` is `git push`. The rule matches from the first word, and also as `xargs <rule>`. A trailing ` *` that is the only wildcard also matches the bare command, and `git:*` matches `git` and `git ...`.
- Unlike a permission rule, a hook `if` rule strips no wrapper: `timeout 5 git push`, `nohup git push`, `env git push`, and `bash -c 'git push'` do not match `Bash(git *)`.
- A command with a `$()`, backtick, or `$VAR` that Claude Code does not read in place is matched only by a rule of one word and `*`, such as `Bash(rm *)` or `Bash(rm:*)`, against the outer and inner commands. Any other rule runs the hook. Claude Code reads in place a substitution that is the whole value of an assignment or sits in double quotes beside other text, and reads `"$(cat <<'EOF' ... EOF\n)"` as its text.
- The hook runs whatever the rule when Claude Code cannot read the command: a `{ }` group, `(( ))`, `case`, `select`, a function, `<()` or `>()`, a `{fd}>` redirection, a redirection after a group or loop, backslash-escaped whitespace, a `${}` expansion, arithmetic on a variable, an unquoted here-document, or a command that does not parse. Claude Code 2.1.328 also reads commands that hold `(` differently under two settings it loads at run time, so a live session can differ from this for those commands.
- `Edit(path)` covers `Edit`, `Write`, `MultiEdit`, and `NotebookEdit`, with gitignore patterns: `//path` from the filesystem root, `~/path` from home, `/path` and `path` from the project root, and a bare name such as `.env` at any depth. `Tool(param:value)` matches a top-level input field.

</details>

### Decisions {#decisions}

Each command reports one decision.

- `block`: exit 2, or exit 0 with a JSON reply that has `"permissionDecision": "deny"`, `"decision": "block"`, or `"continue": false`.
- `allow`: any other exit 0.
- `error`: any other non-zero exit.
- `timeout`: the command ran past its timeout.

{% <details summary="failClosed, events where exit 2 cannot block, and context lines"> %}

With `failClosed: true`, Claude Code treats a hook failure as exit 2 for its event, and on `PermissionRequest` denies the request. [Claude Code hook mappings](@/docs/targets/claude-reference.md#hook-mappings) lists the events and handlers that ignore it.

Exit 2 cannot stop anything on `SessionStart`, `SessionEnd`, `Notification`, `PreCompact`, and `PostCompact`, so it reads as `error` there. On `PostToolUse` the tool already ran, so `block` sends stderr back to the model. A `context` line marks output the tool adds to the session: plain stdout on `SessionStart` and `UserPromptSubmit`, or a JSON reply's `additionalContext`.

{% </details> %}

<details>
<summary>How other tools read replies</summary>

### Gemini replies

Reads stdout, or stderr when stdout is empty. A JSON `"decision": "deny"` or `"block"`, `"continue": false`, or plain text with an exit other than 0 and 1 is `block`. No text, or exit 1, is `error`. `SessionStart`, `SessionEnd`, `Notification`, and `PreCompress` ignore decisions, so a block there reads as `error`. Only a JSON `additionalContext` reaches the model; plain stdout goes to the user.
### Trae replies

Decisions follow the Claude Code rules above. On a successful exit, a `context` line marks nonempty plain stdout on `SessionStart` and `UserPromptSubmit`. JSON `hookSpecificOutput.additionalContext` counts on `SessionStart`, `UserPromptSubmit`, `PreToolUse`, and `PostToolUse`. `Notification` ignores stdout, including JSON; failed or timed-out hooks add no context. See [Trae's hook reference](https://docs.trae.ai/ide/hook-configuration-reference).
### OpenHands replies

Blocks only on `PreToolUse`, `UserPromptSubmit`, and `Stop`: on exit 2, or a JSON `"decision": "deny"` or `"continue": false` at any exit code. A `context` line marks a JSON `additionalContext` on `UserPromptSubmit`, `Stop`, and `SessionStart` only. OpenHands SDK 1.62.0 and later queue `SessionStart` context and send it once, after the system prompt.
### Goose replies

Blocks only on `PreToolUse` and `Stop`: on exit 2, or stdout starting with `{` whose `decision` is `"block"`, at any exit code. Exit 0 with empty stdout or `"decision": "allow"` allows. Anything else is `error`, or `block` with `x-goose.on_failure: block`.
### Cursor replies

Exit 2 blocks on `beforeSubmitPrompt` and the permission events: `beforeShellExecution`, `beforeMCPExecution`, `beforeReadFile`, `beforeTabFileRead`, `subagentStart`, and `preToolUse`. At exit 0, a permission event blocks on `"permission": "deny"`, on `"ask"` (except `preToolUse`, which does not enforce it), and on output that is not a valid JSON reply; no output fails open. `beforeSubmitPrompt` blocks on `"continue": false`. Other failures fail open as `error`, or block with `failClosed: true`.
### Crush replies

Exit 2 blocks the tool call; exit 49 also halts the whole turn, with a note. On any other exit, a JSON object on stdout applies as on exit 0; without one, a non-zero exit and a timeout do not block. A reply blocks on `"decision"` `"deny"` or `"block"`, and halts the turn on `"halt": true` or `"continue": false`. A `hookSpecificOutput` adds Claude Code's fields over the top-level ones, and its `permissionDecision` wins when set. A top-level field of the wrong type voids the reply. A `context` line marks `context` or `additionalContext`.
### Factory replies

Exit 2 blocks, except on `Notification`, `SubagentStop`, `SessionStart`, and `SessionEnd`, where it reads as `error`; `PreCompact` reads as a manual compaction, which exit 2 blocks. On any other exit, a JSON reply applies as on exit 0; plain or empty stdout on a non-zero exit, and JSON that cannot be applied (a wrong type, an unknown decision, or another event's `hookEventName`), read as `error`. `PreToolUse` blocks on a deny from `permissionDecision`, or from the older top-level `decision: "block"` when `permissionDecision` is not set. `"ask"` reads as `allow` with a note, since Factory's normal permissions then decide. `PostToolUse`, `UserPromptSubmit`, `Stop`, and `PreCompact` block on `"decision": "block"`. `"continue": false` blocks on `PreToolUse`, `PostToolUse`, `UserPromptSubmit`, and `PreCompact`, and stops nothing elsewhere. With `failClosed: true`, on those four events, a timeout, a start failure, invalid JSON, or any non-zero exit other than 2 blocks.
### Copilot replies

Drops `{"type": "progress"}` lines from stdout and parses the rest as one JSON reply; text that does not parse, or two objects, is no reply. `preToolUse` blocks on any non-zero exit, a command that did not start, or `"permissionDecision"` `"deny"` or `"ask"`. A failure other than exit 2 also counts as `error`, so `--expect block` fails on a hook that never ran. `permissionRequest` blocks on exit 2 or `"behavior": "deny"`; replies merge in order, so a later `"behavior": "allow"` overrides an earlier deny. `agentStop` and `subagentStop` block on `"decision": "block"`. Other events cannot block: failures read as `error`, except exit 2 on `postToolUseFailure`, which adds context. A timeout fails open everywhere. PascalCase events decide as their camelCase twins.
### Qoder replies

Exit 2 blocks on `UserPromptSubmit`, `PreToolUse`, `Stop`, `SubagentStop`, `PreCompact`, `ConfigChange`, `Elicitation`, and `ElicitationResult`, and any non-zero exit blocks on `WorktreeCreate`. Other failures read as `error`; `StopFailure` and `InstructionsLoaded` ignore the result. At exit 0, a JSON reply blocks on:

- `"continue": false`
- `"decision": "deny"`, where exit 2 blocks
- `permissionDecision` `"deny"` or `"ask"` on `PreToolUse`, which wins over `decision`
- a `decision.behavior` of `"deny"` on `PermissionRequest`
- an `action` of `"decline"` or `"cancel"` on the elicitation events

A `hookSpecificOutput` without `hookEventName` voids the reply as `error`. A `ConfigChange` with `source: policy_settings` cannot block, so a block there reads as `error`. `TaskCreated`, `TaskCompleted`, `TeammateIdle`, and `Setup` have no documented decision rules, so Qoder is not run for them. `QueryEnd` documents no decision either, so a reply that carries a decision (`continue: false`, `decision`, or a `hookSpecificOutput` decision) is not counted, with a note to use `Stop` to check for unfinished work. Exit 2 stays an `error`. When the spec sets a `timeout` above 15, a note says `hook run` stops a `QueryEnd` hook at 15, Qoder's documented maximum. A handler's `if` glob in parentheses matches the `command` of `Bash` or the `file_path` of a file tool; a glob on another tool is not run.
### Antigravity replies

Antigravity ignores a failed user or workspace hook, so a timeout, a hook that did not start, a non-zero exit, a reply that is not a JSON object, and an unlisted `PreToolUse` decision all read as `allow`, with a note, on every event. A `PreToolUse` reply without `decision` also reads as `allow`. Organization-required hooks stay fail-closed, which `hook run` cannot see. A field of the wrong type on a listed decision still reads as `error`, not counted. Antigravity results are assumed, so a CI check of an Antigravity gate needs `--include-assumed`; without it, `--expect` warns that the result differs and does not count it. On `PreToolUse`, `"decision": "auto_approve"` is `allow`, with a note that explicit user rules still apply; `"deny"` blocks; `"force_ask"` blocks, with a note that Antigravity asks the user. `"allow"` (which defers to the next hook or default policy) reads as `allow`, and `"ask"` and `"deny_unless_prior_grant"` (which saved permissions can let through) read as `block`; `hook run` cannot see either, so none of the three is counted. On `Stop`, `"decision": "continue"` keeps the agent running and reads as `block`; any other value allows. `PostToolUse`, `SessionStart`, `PreInvocation`, and `PostInvocation` allow on a JSON object. `hook run` builds no `SessionStart` payload; pass `--payload <file>`.
### Cline replies

Ignores the exit code and reads stdout as JSON: the last line starting `HOOK_CONTROL` and a tab, else the whole stdout. On `PreToolUse` and `PostToolUse`, `"cancel": true` blocks and stops the Cline run; on `PostToolUse` the tool already ran. Empty stdout and other JSON allow, and a non-zero exit adds a note that Cline ignores it. Stdout that is not JSON reads as `error` and a timeout as `timeout`, each with a note that Cline goes on as if the hook allowed. A `context` line marks `context`, `contextModification`, or `errorMessage`. When other specs reach Cline on the same event, sync writes them into one script that shares stdout, so the result is not counted, even with `--include-assumed`.
### Kiro replies

CLI V3 blocks on exit 2 on `PreToolUse`. Another non-zero exit there reads as `error`, not counted, since Kiro's docs disagree on whether it blocks. `UserPromptSubmit` reads exit 2, or exit 0 with `{"decision": "block"}` (top level or under `hookSpecificOutput`), as `block`, with a note that this needs Kiro CLI 3.7 or later; earlier releases send the prompt. Any other non-zero exit reads as `allow`, since Kiro still sends the prompt. `Stop` reads exit 1, or exit 0 with `"decision": "block"` in either shape, as `block`, with a note that Kiro keeps the agent running; exit 2 and other non-zero exits there are informational and read as `allow`. A decision under `hookSpecificOutput` wins over a top-level one. Other non-zero exits on `PostToolUse` read as `error`. A `context` line marks prompt stdout at exit 0 and a Stop continuation's `reason`.
### Windsurf replies

Devin CLI blocks on exit 2, or exit 0 with `"decision": "block"`, on `PreToolUse`, `PermissionRequest`, `UserPromptSubmit`, and `Stop`. `"decision": "approve"`, no decision, and plain stdout allow. Another non-zero exit is `error`. Not counted: a block on `PostToolUse`, `PostCompaction`, `PreCompact`, `PostCompact`, `SessionStart`, or `SessionEnd`; a reply on a non-zero exit, except exit 2 with `"decision": "block"`; and a `decision` other than `"approve"` or `"block"`. A `PreToolUse` reply with `hookSpecificOutput.updatedInput` gets a note, since Devin CLI merges it into the tool's arguments. A `context` line marks `hookSpecificOutput.additionalContext` on `UserPromptSubmit`, `SessionStart`, and `PostToolUse`. Both count only when `hookSpecificOutput.hookEventName` names the event that ran.
### Augment replies

Exit 2 blocks on `PreToolUse` only. Exit 0 blocks with `permissionDecision: "deny"`, `decision: "block"` (inside `hookSpecificOutput` on `Stop` and `PostToolUse`), or `"continue": false`, on `PreToolUse`, `PostToolUse` and `Stop` only; `Stop` adds a note that Auggie 1.x runs it in the background. On `SessionStart`, `SessionEnd`, `PromptSubmit` and `Notification` the same reply reads as allow, with a note: Auggie does not act on it there. A `context` line marks plain stdout on `SessionStart` and `hookSpecificOutput.additionalContext` at exit 0, as on Claude Code.

</details>

The run exits 1 if a counted command times out or errors, two counted tools disagree, or a counted tool disagrees with `--expect allow` or `--expect block`. Use this exit status for CI checks.

### Assumed results {#assumed-results}

Undocumented behavior and gaps in the preview can lead to assumptions. `hook run` runs those commands and labels the results, for example `(assumed: shell, timeout)`. Pass `--include-assumed` to count those results in `--expect` and comparisons.

{% <details summary="What is assumed, and how assumed results are counted"> %}

`hook run` prints one line per assumption. It warns when an assumed result disagrees with the counted results. A summary such as `0 checked, 1 assumed (not counted; --include-assumed to count)` shows which results counted. With `--expect`, a run with only assumed results fails and asks for `--include-assumed`. In JSON, each target has `assumptions` (`item`, `value`, `reason`) and `counted`.

| Assumption | Targets | What `hook run` assumes |
|---|---|---|
| Shell | Cursor, Kiro, Windsurf, Copilot's `command` form, Qoder without `shell` | `sh -c` on macOS and Linux, only for a script path with plain or single-quoted arguments. A command with shell syntax, such as a pipe, is not run, with a note to use a script path; Windows is not run. Copilot's and Qoder's exec form (`args`) runs with no shell and assumes none. |
| Shell | Factory | The preview still marks `sh -c` as assumed. It accepts plain commands and single-quoted arguments, including script paths, but skips shell operators, general expansions, and Windows commands. This is a local diagnostic limit; Factory documents its launcher. |
| Shell | Antigravity, on Windows | `cmd.exe /d /s /c`: the hooks page names `cmd.exe`, not its flags. macOS and Linux run `sh -c`, which the page documents. |
| Timeout | Cursor, Windsurf | 30 seconds when the spec sets none. Set `timeout` to remove it. |
| Timeout | Kiro | 60 seconds for `timeout: 0`, which Kiro documents as no limit. |
| Working directory | Copilot | The project root for a hook without `cwd`. With `cwd`, a relative exec path resolves from it. |
| Working directory | Qoder, Antigravity, Windsurf | The project root, since the docs do not say. A command starting `"${QODER_PROJECT_DIR}"/` counts as a script path, with the variable set to the root; Windsurf sets `DEVIN_PROJECT_DIR` the same way. |
| Working directory | Factory | The preview uses the project root and sets `FACTORY_PROJECT_DIR` to it. A command starting `"$FACTORY_PROJECT_DIR"/` counts as a script path. Native hooks use Droid's current working directory, which can differ from the repository root. |
| Working directory | Cline | The project root, where Cline uses the directory the CLI started in. |
| `jq`, `coreutils` | Crush | Crush v1.0 uses Turtle core utilities by default on every platform and has a built-in `jq`. `hook run` uses `PATH` for these commands and marks results assumed when it reaches one in the embedded shell. |

Crush can select `turtle`, `system`, `auto`, or `off` through `options.coreutils`. `hook run` uses the host result without resolving Crush's setting. The assumption covers inline commands and scripts interpreted by the embedded shell. A shebang runs an external interpreter. [Crush v1.0 release notes](https://github.com/charmbracelet/crush/releases/tag/v1.0.0).

[Factory documents](https://docs.factory.com/harness/hooks#how-hooks-run) `/bin/sh -c` on macOS and Linux for commands without `args`, outside per-command sandboxing. On Windows it uses an absolute `ComSpec` path, or `cmd.exe` otherwise, with `/d /s /c`. The preview restrictions above do not describe native launcher support.

{% </details> %}

### Counted and assumed results

{% <details summary="Which results are counted"> %}
A `not counted` result is one the replies above mark `not counted`. It stays out of `--expect` and the comparison even with `--include-assumed`, though with that flag a timeout or error from another of that tool's commands still fails the run.

Kiro is not run for an `agent` action, which runs no command; a hook with `confirm`, which asks the user first; and every trigger but `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, and `Stop`, whose event data the docs do not show.

A Cursor hook spec uses Cursor's own event names, so other tools are not run. A Copilot hook spec with a PascalCase event such as `PreToolUse` also runs on Claude Code, which counts, so `--expect` checks Claude Code and shows Copilot beside it.

The Cline VS Code extension also honors valid reply JSON after a nonzero exit and logs a warning. A valid reply with `"cancel": true` cancels the run; a nonzero exit alone does not make a reply cancel it. See [Cline hook reply rules](@/docs/targets/cline-reference.md#hooks) and the [VS Code reply parser](https://github.com/cline/cline/blob/a459f1d04dea030833b558be645011ab739c463b/apps/vscode/src/core/hooks/hook-factory.ts#L471).
{% </details> %}

## JSON output

`--format json`, or `--json`, prints the same results as one JSON object. The exit code is the same as in text.

{% <details summary="JSON fields and example"> %}

`--format json`, or `--json`, prints the same results as one JSON object; `--json` fails with any other `--format`. Each target has a `decision` (`allow`, `block`, `error`, `timeout`, or `not run` with a `reason`), its `warnings`, its `assumptions`, whether it is `counted`, and one entry per command. `exit_code` is `null` after a timeout or a command that did not start. `error` holds the reason the run fails. When a target cannot be set up, such as a matcher that is not a valid pattern, the object still prints, with `error` naming that target. No handler runs: each target checked before it is listed as `not run` and not `counted`. One that was ready to run, or that a matcher or `if` skipped, gives the setup failure in its `reason`, after any skip reason, and has no commands. The exit code is the same as in text:



```json
{
  "hook": "protect-files",
  "targets": [
    {
      "target": "claude",
      "decision": "block",
      "event": "PreToolUse",
      "trigger": "Write",
      "async": false,
      "commands": [
        {
          "command": ".claude/hooks/protect-files.sh",
          "decision": "block",
          "exit_code": 2,
          "elapsed_ms": 12,
          "timed_out": false,
          "stdout": "",
          "stderr": "Blocked: .github/workflows/tests.yml is protected.\n",
          "adds_context": false
        }
      ],
      "notes": [],
      "warnings": [],
      "assumptions": [],
      "counted": true
    }
  ]
}
```

{% </details> %}

## Sample event inputs

A tool that lacks the input a flag needs is not run, and the other tools still run. In each row, `tool_response` holds placeholder values, and session IDs and transcript paths are made up. Where a section lists several tool names, `hook run` calls the first one the matcher matches. Gemini, Trae, Goose, Cursor, Crush, Windsurf, and Augment read the matcher as an unanchored regular expression.

### Claude Code sample events

{% <details summary="Events for Claude Code"> %}
`--edit` calls `Write`, `Edit`, or `MultiEdit`, with an absolute `tool_input.file_path`. `SubagentStart` needs no input and starts `general-purpose`, `Explore`, or `Plan`.
{% </details> %}

### Codex sample events

{% <details summary="Events for Codex"> %}
`--edit` calls `apply_patch` with an `*** Add File:` or `*** Update File:` patch in `tool_input.command`, and `Edit` and `Write` match it.

For `PreCompact` and `PostCompact`, pass `--payload <file>` with `"trigger": "manual"` or `"trigger": "auto"`. A selective matcher needs a string `trigger`. If it is missing or has another type, `hook run` reports `AAI-302` before running handlers.
{% </details> %}

### Gemini sample events

{% <details summary="Events for Gemini"> %}
`--edit` calls `write_file` or `replace`, with an absolute `tool_input.file_path`; `--bash` calls `run_shell_command`. A `SessionStart` source must match exactly.
{% </details> %}

### Trae sample events

{% <details summary="Events for Trae"> %}
`--bash` calls `RunCommand`. Trae lists no edit tool input, so Trae is not run on `--edit`.
{% </details> %}

### OpenHands sample events

{% <details summary="Events for OpenHands"> %}
`--bash` calls `terminal`. The file editor's input is undocumented, so OpenHands is not run on `--edit`. A `*` or empty matcher matches all; one with a regex character, or written `/re/`, must match the whole tool name; any other is an exact name.
{% </details> %}

### Goose sample events

{% <details summary="Events for Goose"> %}
`--bash` calls `shell`; `--edit` calls `write` or `edit`. `PostToolUse` holds a placeholder `tool_output` in place of `tool_response`: a tool result with an empty `content` list and `isError: false`. `BeforeShellExecution` and `AfterShellExecution` take `--bash`, and `AfterFileEdit` and `BeforeReadFile` take `--edit`. The matcher applies to `matcher_context`; one that does not compile, such as `*`, skips the rule.
{% </details> %}

### Cursor sample events

{% <details summary="Events for Cursor"> %}
`--bash` builds `beforeShellExecution` and `afterShellExecution`, and `preToolUse` and `postToolUse` on the `Shell` tool. `--edit` builds `afterFileEdit` only, so on `preToolUse` and `postToolUse` Cursor is not run. `--prompt` builds `beforeSubmitPrompt`.
{% </details> %}

### Crush sample events

{% <details summary="Events for Crush"> %}
`hook run` builds only `PreToolUse` and reports other Crush events as not run, so `--prompt` does not apply. `--bash` calls `bash`. `--edit` calls `edit` or `write`. The payload sets both `event` and `hook_event_name` to `PreToolUse` and supplies a sample `tool_use_id`. An invalid matcher makes Crush skip the hook. The diagnostic reports it and applies valid matchers to the lowercase tool name.
{% </details> %}

### Factory sample events

{% <details summary="Events for Factory"> %}
`--bash` calls `Execute`. `--edit` calls `Create`; when the matcher picks `Edit` or `ApplyPatch`, Factory is not run. `--prompt` builds `UserPromptSubmit`. Empty or `*` matches everything, letters and `\|` list exact names, and anything else is a case-sensitive regular expression.
{% </details> %}

### Antigravity sample events

{% <details summary="Events for Antigravity"> %}
`--bash` calls `run_command`; `--edit` calls `write_file` (arguments `Path`, `Content`, `Overwrite`, `Append`) or `edit_file` (`Path`, `Target`, `Replacement`), whichever the matcher matches first. Matchers compare the active tool name verbatim, so the retired names `view_file`, `write_to_file`, and `replace_file_content` match nothing. Antigravity has no prompt event; `PreInvocation`, `PostInvocation`, and `Stop` take `--payload`. The matcher must match the whole tool name; empty or `*` matches everything.
{% </details> %}

### Copilot sample events

{% <details summary="Events for Copilot"> %}
`--bash` builds `preToolUse` and `postToolUse` on `bash`, and `PreToolUse` on `Bash`. `--prompt` builds `userPromptSubmitted` or `UserPromptSubmit`. `--edit` is refused, and so is `--bash` on `PostToolUse`. A camelCase matcher is anchored as `^(?:PATTERN)$`. Copilot runs JavaScript regexes, so a matcher with inline flags, lookaround, backreferences, `(?P<name>)`, POSIX classes, or Go-only escapes such as `\A` is not run.
{% </details> %}

### Qoder sample events

{% <details summary="Events for Qoder"> %}
`--bash` calls `Bash`. `--edit` calls `Write`; when the matcher picks `Edit`, Qoder is not run. Empty or `*` matches everything, letters and `\|` list exact names, and anything else is a regular expression.
{% </details> %}

### Cline sample events

{% <details summary="Events for Cline"> %}
`--bash` calls `run_commands`; `--edit` calls `editor` (a model whose id holds `gpt` or `codex` calls `apply_patch` instead, which a note says). `--prompt` builds `UserPromptSubmit`, with a note that the CLI may not send that event. Cline has no matcher, so every hook fires; a portable `match` kind runs the script's tool name check, which allows a call to another tool. `PreCompact` is not run.
{% </details> %}

### Kiro sample events

{% <details summary="Events for Kiro"> %}
`--prompt` supplies `UserPromptSubmit`; `Stop` needs no input. Tool events require `--payload`; `--bash` and `--edit` are refused. CLI V3 ignores prompt and Stop matchers. See [Kiro matchers](@/docs/cli-reference/hook-diagnostics.md#kiro-hook-run-matchers).
{% </details> %}

### Windsurf sample events

{% <details summary="Events for Windsurf"> %}
`--bash` builds `PreToolUse`, `PostToolUse`, and `PermissionRequest` on `exec`. `--prompt` builds `UserPromptSubmit`; `Stop` and `PostCompaction` need no input. `--edit` is refused. `SessionStart`, `SessionEnd`, `PreCompact`, and `PostCompact` take `--payload`. The matcher applies to `tool_name`, so a Claude-style `Bash` matcher does not fire. `PreCompact` and `PostCompact` accept `manual` or `auto`; a matcher on another event is not run.
{% </details> %}

### Augment sample events

{% <details summary="Events for Augment"> %}
`hook run` sends the tool names Auggie 1.x sends: `--bash` calls `bash`; `--edit` calls `edit`, or `write` when the matcher names only that. Matchers follow Auggie 1.x: case-insensitive, and the 0.x names `launch-process`, `str-replace-editor`, and `save-file` still match `bash`, `edit`, and `write`. For an Auggie 0.x payload, pass `--payload <file>`; its matcher is still read the 1.x way. `--prompt` builds `PromptSubmit`, with the text in `user_prompt`. `Stop`, `SessionEnd`, and `Notification` need no input: `Stop` sends `agent_stop_cause: "end_turn"`, and `Notification` sends `notification_type: "info"` with an empty `notification_message`. Every event carries `hook_event_name`, `hook_type`, `cwd`, `conversation_id`, and `workspace_roots`.
{% </details> %}

## Matcher and plugin limits

Gemini and Augment matchers compile as Go regular expressions, which reject a few JavaScript forms such as lookahead. Gemini CLI and Auggie would run those, and `hook run` compares them as a literal name. `GEMINI_PLANS_DIR` is not set.

OpenCode and Kilo run hooks as plugins and Zed as tasks, so they are not run. OpenCode V2 plugins receive native event JSON on stdin; the command does not simulate their runtime.

### Kiro matchers {#kiro-hook-run-matchers}

{% <details summary="Kiro matcher rules"> %}
Kiro tool matchers without regular-expression syntax select tool IDs, the documented `read`, `write`, `shell`, and `web` categories, or source tags. They support `*` and `?` wildcards and also try an unanchored regular expression against the tool ID. A matcher with regular-expression syntax uses that expression only.

`@mcp`, `@builtin`, `@server`, and `@server/tool` select MCP or built-in tools. `execute_bash` and `execute_pwsh` selectors match each other. CLI 2.x aliases are not expanded.

`@powers`, `spec`, `subagent`, and `context` are not run because their complete tool membership is undocumented. A named MCP selector is also not run when underscores make its server/tool boundary ambiguous. Use an anchored regular expression against the internal tool ID.
{% </details> %}

## Sources

{% <details summary="Vendor docs and pinned source"> %}

Each tool's hook behavior is checked against these vendor docs and pinned source:

- **Claude Code:** [Hooks guide](https://code.claude.com/docs/en/hooks-guide).
- **Codex:** [Hooks](https://learn.chatgpt.com/docs/hooks).
- **Copilot:** [Hooks reference](https://docs.github.com/en/copilot/reference/hooks-reference), [using hooks with Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/use-hooks).
- **Cursor:** [Hooks](https://cursor.com/docs/hooks).
- **Gemini CLI:** [Hooks reference](https://geminicli.com/docs/hooks/reference/), [file system tools](https://geminicli.com/docs/tools/file-system/), source [`c6bccb7`](https://github.com/google-gemini/gemini-cli/tree/c6bccb7ecbf6d8368d995455dd725ed34466faad/packages/core/src/hooks).
- **Qoder:** [Hooks](https://docs.qoder.com/cli/hooks), [hooks reference](https://docs.qoder.com/cli/hooks-reference).
- **Factory:** [Hooks](https://docs.factory.com/harness/hooks).
- **Devin CLI:** [Hooks](https://docs.devin.ai/cli/extensibility/hooks), [commands triggered by session events](https://docs.devin.ai/cli/extensibility/hooks/lifecycle-hooks).
- **Antigravity:** [Hooks](https://antigravity.google/docs/hooks).
- **Kiro:** [Hooks](https://kiro.dev/docs/hooks), [hook types](https://kiro.dev/docs/hooks/types), [hook actions](https://kiro.dev/docs/hooks/actions), [CLI V3 migration](https://kiro.dev/docs/cli/v3/hooks-migration), [built-in tools](https://kiro.dev/docs/tools).
- **Trae:** [automate actions with hooks](https://docs.trae.cn/ide_automate-actions-with-hooks), [hook reference](https://docs.trae.cn/ide_hook-configuration-reference).
- **Augment:** [Hooks](https://docs.augmentcode.com/cli/hooks).
- **OpenHands:** [Hooks](https://docs.openhands.dev/openhands/usage/customization/hooks), source [`fad6377`](https://github.com/OpenHands/software-agent-sdk/tree/fad63774459171b08f889b12fd3b4d6346168c3e/openhands-sdk/openhands/sdk/hooks).
- **Goose:** [Hooks](https://goose-docs.ai/docs/guides/context-engineering/hooks/), source `v1.64.0`: [hooks page](https://github.com/aaif-goose/goose/blob/v1.64.0/documentation/docs/guides/context-engineering/hooks.md), [runner](https://github.com/aaif-goose/goose/blob/v1.64.0/crates/goose/src/hooks/mod.rs) and [tool hooks](https://github.com/aaif-goose/goose/blob/v1.64.0/crates/goose/src/agents/state_machine/tool_hooks.rs).
- **Cline:** source [`39ff235`](https://github.com/cline/cline/tree/39ff2359f7e08231281539696e48a166ce49270c/sdk/packages/core/src/hooks): [`hook-file-hooks.ts`](https://github.com/cline/cline/blob/39ff2359f7e08231281539696e48a166ce49270c/sdk/packages/core/src/hooks/hook-file-hooks.ts#L234-L254), [`subprocess-runner.ts`](https://github.com/cline/cline/blob/39ff2359f7e08231281539696e48a166ce49270c/sdk/packages/core/src/hooks/subprocess-runner.ts#L68-L97), [tool schemas](https://github.com/cline/cline/blob/39ff2359f7e08231281539696e48a166ce49270c/sdk/packages/core/src/extensions/tools/schemas.ts#L149-L224).
- **Crush:** source [`76cc5c5`](https://github.com/charmbracelet/crush/tree/76cc5c574e15072b15aaed0f4f843a5711fae0d9/internal): [`config/config.go`](https://github.com/charmbracelet/crush/tree/76cc5c574e15072b15aaed0f4f843a5711fae0d9/internal/config/config.go), [`hooks/input.go`](https://github.com/charmbracelet/crush/tree/76cc5c574e15072b15aaed0f4f843a5711fae0d9/internal/hooks/input.go), [`hooks/runner.go`](https://github.com/charmbracelet/crush/tree/76cc5c574e15072b15aaed0f4f843a5711fae0d9/internal/hooks/runner.go), [`shell/dispatch.go`](https://github.com/charmbracelet/crush/tree/76cc5c574e15072b15aaed0f4f843a5711fae0d9/internal/shell/dispatch.go), [`shell/run.go`](https://github.com/charmbracelet/crush/tree/76cc5c574e15072b15aaed0f4f843a5711fae0d9/internal/shell/run.go); replies from tag [`v0.101.0`](https://github.com/charmbracelet/crush/tree/v0.101.0/internal/hooks): [`hooks/input.go`](https://github.com/charmbracelet/crush/blob/v0.101.0/internal/hooks/input.go), [`hooks/runner.go`](https://github.com/charmbracelet/crush/blob/v0.101.0/internal/hooks/runner.go).
- **`hook run` shell:** [mvdan.cc/sh](https://github.com/mvdan/sh) and its [core utilities](https://github.com/mvdan/sh/blob/b5028a3332a4d5d5a6cc62a999c1ba7993eb3627/x/coreutils/coreutils.go), [gojq](https://github.com/itchyny/gojq).
{% </details> %}
