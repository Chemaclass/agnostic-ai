+++
title = "Approvals"
description = "Choose who answers permission prompts in your coding tools."
weight = 73

[extra]
group = "Workflows"
+++

# Approvals

Choose how your tools handle permission prompts. `ask` keeps the tool's prompts, `edits` approves supported project edits, `review` uses the tool's own reviewer, and `yolo` lets an agnostic-ai hook approve every call, one at a time. Check [which modes your tool supports](#per-tool).

## What yolo approves

`yolo` approves every call your tool asks about. That includes deletes, `git push`, network access such as `curl`, package installs, `sudo`, and reads of credential files such as `~/.ssh/id_ed25519`. It approves them in every permission mode of the tool, including auto and bypass-permissions mode. Only [your own rules](#what-still-asks) still ask.

In Claude Code the hook also answers the agent's questions: each question gets its first option. For "Should I merge them?" with the options "Merge all twelve", "All except #207" and "Leave them open", the hook picks "Merge all twelve" and you never see the question. Tell your agents to put the safe choice first. When the agent asks to leave plan mode, the hook approves its plan.

The hook answers questions only in Claude Code. In Codex, Kiro, Qwen Code and Qoder you answer every question, in `yolo` too: the hook never approves one of their question tools without an answer. Their docs, read on 2026-12-06, describe no hook reply that carries an answer:

| Tool | What its docs say |
|---|---|
| Codex | A `PermissionRequest` reply allows or denies. "Don't return `updatedInput`, `updatedPermissions`, or `interrupt` for `PermissionRequest`" ([hooks](https://learn.chatgpt.com/docs/hooks.md)). The docs name no question tool. |
| Kiro | `decision.behavior` "accepts only `allow` and `deny`", and the hook "cannot ... change the tool's input" ([hook types](https://kiro.dev/docs/hooks/types.md)). Its tool list has no question tool. |
| Qwen Code | A `PermissionRequest` reply may carry `updatedInput`, but "a replacement that needs a decision the hook cannot make, such as an answer from the user, goes to the approval prompt instead" ([hooks](https://github.com/QwenLM/qwen-code/blob/main/docs/users/features/hooks.md)). |
| Qoder | An allow may carry `updatedInput`, shown only for a shell `command`. The docs name the question tool `AskUserQuestion` ([permissions](https://docs.qoder.com/cli/permissions)) and describe no hook reply that carries an answer ([hooks](https://docs.qoder.com/cli/hooks)). |

We did not run any of this against the tools. Their docs also do not say whether a question tool goes through the `PermissionRequest` hook. The hook asks for any tool named `AskUserQuestion`, `ask_user_question` or `request_user_input`.

Use `yolo` only in a sandbox, container, or throwaway worktree, or where a mistake is cheap. The hook reads the tool name and input. It cannot see what a command does after it starts, so a script, a Makefile target or a test can do anything.

## Turn it on

Add the built-in and the mode to your [home config](@/docs/global-configuration.md), `$AGNOSTIC_AI_HOME/agnostic-ai.yaml`. This example enables the hook for Claude Code and Codex.

```yaml
targets: [claude, codex]
builtins: [approvals]
approvals:
  mode: yolo
```

```bash
agnostic-ai sync --scope user
agnostic-ai approvals status
```

A user-level sync installs the `PermissionRequest` hook. Each tool's [setup and limits](#per-tool) still apply. The hook reads the mode on every request, so it follows a mode change without a sync.

### Change it from the companion {#change-it-from-the-companion}

Click the shield beside Home and choose **Supervised**, **Auto-accept edits**, **Auto-review** or **Auto-approve**. Hover or focus a choice to read what it does. Confirm before enabling automatic answers. The menu writes the mode to the file the [settings reference](@/docs/global-configuration-reference.md#global-approvals) names, and adds `approvals` to `builtins` when it is missing.

- A status line under the rows says why a tool still asks, how many tools and folders have their own mode, and which shared keys a local block hides.
- **Supervised** saves only the mode. **Auto-accept edits** also needs other prompts to stay manual. While their own mode key is unset, Claude Code and Qwen Code may still answer prompts with their auto mode. The menu says so and offers **Finish setup…**, which writes the key that shows prompts.
- Choose **Finish setup…** when the menu says your tools need setup. It lists every file `agnostic-ai sync --scope user` would change and every hook and MCP server command your tools will run. Review the list before you apply it: it includes other pending user configuration changes. After it writes the Codex settings, open `/hooks` in Codex once and trust the new entry.
- A change made in the home config or another page shows in the open menu within 2 seconds. When the menu cannot read the server, it hides the approvals rows and the rest still works.

### Change it from the web page {#change-it-from-the-web-page}

Run `agnostic-ai view --scope user` and open **Settings**, then **Approvals and companion**. Its sections follow the companion menu. An open tab reads the settings every 2 seconds while it is visible.

- **Appearance** lets you change Animate companion, Dim when idle and Small companion. A running companion applies a change within 5 seconds.
- **Permissions** holds your approval mode, setup status, Approvals per tool and Ask me before an agent sends a message.
- **Shortcuts** lists the panel keys and shows the current Open from anywhere and Send copied text bindings while the companion runs.
- **App** shows your saved automatic update preference and whether Start at login is on. Change the global shortcuts, Start at login and update checks from the companion's menu. The Start at login value is available while the companion runs. A shortcut another program writes into `companion.json` is put back.

A tab you open from an address or a bookmark is locked: it can only make approvals stricter. To loosen them in your browser, open the companion's **Dashboard** or run `agnostic-ai view --scope user`. Both open an unlocked tab through a file only your account can read. `view` reuses the running server, including the companion's, and opens a new tab.

If your system opens `.html` files in an editor, use the address `view` prints. That tab stays locked. On Windows every tab stays locked because `view` writes no unlock file, so loosen approvals from the companion. See [who can change this](#who-can-change-this).

## Modes

- **`ask`** is the default. Your tool shows its own prompts.
- **`edits`** approves supported Claude Code `Edit` and `Write` requests and complete Codex `apply_patch` requests that only add or update files. This can replace file contents. Every file must be inside the project, normally the nearest Git checkout or the session folder when there is no checkout. One unsafe path leaves the entire request to you. Commands, reads, moves, deletes, questions and plan exits still ask when your tool sends a prompt. Protected paths, ask rules and the decision log still apply. Other tools and Windows fall back to `ask`. The hook also leaves links, `.git`, `.ssh`, `.env` and `.env.*`, Claude Code, Codex and agnostic-ai configuration directories and agnostic-ai configuration files to you. Keep normal isolation in place. A file edit can change a script you run later.
- **`review`** uses your tool's own reviewer and its model calls. `sync --scope user` turns it on in the tool's user settings. The hook stays silent in this mode, so the tool's reviewer can answer. See [settings for each reviewer](@/docs/global-configuration-reference.md#global-approvals-review).
- **`yolo`** lets the hook approve every call unless [a rule of yours](#what-still-asks) matches. Each approval covers that one call. The hook leaves the tool's mode and rules as they are. It changes a call's input only to fill in the answer to a question. In a macOS test it added about 11 ms per prompt.


## Approve reads only {#approve-reads-only}

No mode approves reads and asks for the rest. Use your tool's own allow list instead. The tool matches each call itself, so its checks on chained commands, redirects and paths outside the project stay on. A hook approval turns those checks off.

Write the calls you trust in a settings spec in your home folder, for example `~/.agnostic-ai/settings/context-read.yaml` (these names are Claude Code's spelling):

```yaml
permissions:
  allow:
    - mcp__claude_ai_Slack__slack_search_public
    - mcp__claude_ai_Slack__slack_read_thread
    - mcp__claude_ai_Atlassian__getJiraIssue
    - Bash(gh pr view:*)
```

Keep `approvals` at `ask`. Preview the change, then write it:

```bash
agnostic-ai sync --scope user --dry-run
agnostic-ai sync --scope user
```

- One file is one group. Add a file per group, and the files merge ([merging](@/docs/spec-format/settings.md#merging)). Delete a file and sync again to remove its rules.
- User-level lists reach Claude Code, CodeBuddy Code and Qwen Code ([which fields reach which tool](@/docs/global-configuration-reference.md)). Other tools get a note. For a project, put the same rules in the project's settings spec ([support by target](@/docs/spec-format/settings-reference.md#support-by-target)). For a tool-neutral spelling of MCP calls, see [permission rules](@/docs/spec-format/settings.md#permission-rules).
- User-level rules apply in every folder.
- Claude Code already runs reads inside the project and its built-in read-only shell commands, such as `ls` and `git log`, without a prompt ([Claude's permissions](https://code.claude.com/docs/en/permissions)). The list only needs the calls it does not know, such as MCP tools.

## Settings

```yaml
approvals:
  mode: ask
  tools:
    codex: ask
  projects:
    ~/Code/sandbox: yolo
  always-ask:
    - "Bash(make deploy*)"
```

- To stop hook approvals, set `AGNOSTIC_AI_APPROVALS=ask` for the session or `approvals.mode: ask` in the project's `agnostic-ai.yaml` or `agnostic-ai.local.yaml`. Otherwise, the home config uses `projects`, `tools`, and `mode` in that order. See [how to turn off a native reviewer](#turn-it-off-fast).
- A project can set only `approvals.mode: ask`. Project sync installs no approvals hook, and `builtins: [approvals]` in a project has no effect. `validate` reports ignored approvals config and built-in entries.
- `always-ask` lists calls that still ask in `edits` and `yolo`. Use Claude Code's rule form for every tool, as in `Bash(make deploy*)`, `Edit(/docs/**)` or `mcp__github`.

See the [approvals settings reference](@/docs/global-configuration-reference.md#global-approvals).

## What still asks {#what-still-asks}

In `edits` and `yolo`, a call still asks when it matches a rule you or your project wrote, or when the hook cannot read it. The tool's deny rules come first: a denied call never reaches the hook.

| Request | Why |
|---|---|
| A match in `always-ask` | Your own rule |
| A match in an `ask` rule in the tool's own settings, such as Claude Code's `permissions.ask`. In Kiro, Qwen Code and Qoder, any such rule turns the hook off | A hook approval would skip that prompt |
| An edit of a [protected path](@/docs/spec-format/settings.md#protected-paths) that the project's settings specs mark `decision: ask` or `deny`. Also any shell command or other tool that names that path, a path under it, or a folder inside the project that holds it, such as `rm -rf ui` for `ui/embedded/` | The project asked to guard it, and the hook cannot tell a read from a write |
| A shell command that names a path a `Read` or `Edit` ask rule matches, a path under it, or a folder inside the project that holds it | Your own rule |
| A shell command the hook cannot read word for word, such as one with `$(...)` or a variable, whose text holds a protected path or a rule's path, such as `D=ui/embedded; rm -rf "$D"` | The command may name that path |
| A Claude Code question with no options, the same question twice, or one the hook cannot read | No first option to choose |
| A question from Codex, Kiro, Qwen Code or Qoder | No documented hook reply carries an answer |
| A request the hook cannot read: a broken payload, a shell call with no command, an edit with no path, a patch it does not read, or a project config or settings spec that does not parse | The hook cannot check your rules |
| Any request with `AGNOSTIC_AI_APPROVALS=ask`, a project `approvals.mode: ask`, or a `tools` or `projects` entry of `ask` | You asked for prompts there |

The log and the companion name the source of an ask in `yolo`: `always-ask` for your own list, `protected-path` for a protected path of the project's settings specs, and `tool-settings` for an ask rule in the tool's settings, such as `permissions.ask` in Claude Code's `.claude/settings.json`. A call that matches your list and a tool rule shows `always-ask`. A protected path that sync also wrote as an `Edit` ask rule shows `protected-path`.

The project folder itself, `.`, `..` and folders above the project do not count as naming a guarded path, so the hook approves `git add .` and `go test ./...`. A shell command can reach a guarded file without naming it: through a glob from the project root, a variable set elsewhere, `git reset --hard` or a script. The hook approves those too. Project sync also enforces protected paths in the tools themselves: Claude Code gets permission rules, and Codex gets a hook that blocks the edit.

## What you see in the companion

After the first approval, the [chat row shows its approval count](@/docs/cli-reference/companion.md#approvals). Codex skips the prompt for an approved call. Claude Code can show it briefly, then closes it when the hook approves. A question the hook answers counts as an approval and never shows as **Asks you a question**. Calls that still need you show **Needs permission**.

## Answer from the companion {#answer-from-the-companion}

Turn this on to answer a Claude Code or Codex prompt from the companion row, without switching to the terminal. It is off by default.

```yaml
# $AGNOSTIC_AI_HOME/agnostic-ai.yaml or its local/ file
builtins: [approvals]
approvals:
  mode: ask
  companion: true
```

Run `agnostic-ai sync --scope user` once, then open the companion. Or turn on **Answer permission requests from the companion** in the ⋯ menu or the web settings. When **Finish setup…** appears, choose it to review and apply the changes to your tools' settings. If the switch still says **Setup required**, follow the instructions below it.

When Claude Code asks to run `touch a.txt`, the row shows the whole command with **Approve** and **Deny**. **Approve** runs that one call. **Deny** blocks it, and Claude Code reads "Denied in Agnostic Companion". The terminal prompt stays open the whole time, so you can still answer there.

- The hook waits for a click only when the request is left to you: mode `ask`, a match in [your rules](#what-still-asks) in `yolo`, or a prompt in `review`. A request the hook approves, and a question it answers, never waits.
- It waits only while the companion is open, and only for calls the row can show in full: `Bash`, `Read`, `Write`, `Edit`, `MultiEdit`, and Codex `apply_patch` with the whole patch. The call must be under 8 KB and hold nothing that looks like a credential. A call with an option the row does not show, such as a command run outside the sandbox or an edit that replaces every match, keeps the terminal prompt alone. So do MCP tools, web tools and questions.
- Every request shows the folder it runs in, where its relative paths start. A command also shows whether it runs in the background and its time limit. A request without a folder, or with an option of a shape the row cannot show, keeps the terminal prompt alone.
- The row shows the request from the hook's own copy, never from the chat. A click answers at once. No keyboard key answers. When the request changed before the click, the row says "This request changed. Check it again." and shows the new one.
- Claude Code: the hook waits up to 300 seconds, then leaves the request to the terminal prompt. An answer in the terminal removes the buttons by the next list read. When Claude Code then asks again, the row offers only the new request, and a click on the earlier one answers "This request changed". When two held requests could be the one that waits, the row shows no buttons and the terminal prompt answers.
- Codex: Codex shows its prompt only after the hook ends, so the hook waits at most 60 seconds. The terminal shows "Waiting for your answer in the agnostic-ai companion, then asks here". The row adds **Answer in terminal**, which shows the Codex prompt at once. Esc in the terminal stops the turn, and the row drops the request. The row counts under **Needs you** from the moment the hook holds the request.
- Only Claude Code and Codex on macOS and Linux support it. Codex in `review` never waits, so its reviewer is not delayed. Kiro, Qwen Code and Qoder keep their prompts as they are.
- Only the home config can turn it on. A project file that sets `approvals.companion` is ignored and reported.
- The companion never approves on its own. A click sends the request's id and a digest of what the row showed. The hook acts only when both match the request it holds, and the server checks again that the row still shows that request.
- Only the companion that started the server can answer a request or see it. The companion makes a new secret each launch and hands it to the server in its environment, never on the command line. The server drops it, so no program it starts inherits it. Any program on the machine, under any account, can reach the server's local port. Without the secret it gets 403 for an answer, and the list it reads carries no held request. A server started without the companion has no answer route. [What the secret does not stop](#who-can-change-this) applies here too.
- A held request is saved for the wait in `$AGNOSTIC_AI_HOME/local/approvals/pending/`, which only you can read. A program that runs as you can already write there, or change your tool settings. This feature does not change that limit.
- Each held request leaves one log line with `by: companion`: `approved`, `denied`, or `asked` with rule `companion` when no click came. These lines do not count in **N approved for you**.

## Turn it off fast

Either of these stops hook approvals from the next request, with no sync or restart.

1. Run `agnostic-ai approvals ask`, or click the shield beside Home in the companion list and select **Supervised**. Each writes `approvals.mode: ask` to `$AGNOSTIC_AI_HOME/local/agnostic-ai.yaml`.
2. Set `AGNOSTIC_AI_APPROVALS=ask` for a session or `approvals.mode: ask` in the project's config.

To remove the hooks, drop `approvals` from `builtins` and run `sync --scope user`. When you turn off `review`, a user-level sync also removes the native reviewer settings it wrote. A running reviewer session keeps its mode: switch it in the tool, for example with Shift+Tab in Claude Code.

Claude Code 2.1.283 and later start in auto mode even without that setting. With an explicit `ask` or `edits` in your home config, `sync --scope user` writes `permissions.defaultMode: "default"` for Claude Code and `tools.approvalMode: "default"` for Qwen Code. See [the review table](@/docs/global-configuration-reference.md#global-approvals-review).

## Who can change this {#who-can-change-this}

Any program on the machine can reach the server's local port, including an agent that runs with automatic approvals. So a change that makes approvals less strict needs proof that you asked for it. A change that makes them stricter does not.

- Stricter, from any page of the server's own origin: `ask`, turning off **Approve and Deny** in the list, and turning approval of agent messages back on.
- Less strict, only from the companion or a tab that `view` opened: `edits`, `review`, `yolo`, turning on **Answer permission requests from the companion**, turning off approval of agent messages, and running a sync from a page. The same goes for any change other than `ask` to an approvals block that does not load, since fixing it could turn on the `yolo` it holds. Any other request gets 403 and no file changes.
- The companion proves it with the secret it hands its server at launch. A web tab proves it with a key the server draws at start and keeps in memory. `view` writes a file only your account can read, in an `agnostic-ai/unlock` folder under your user config folder, and opens it. The file sends the browser to the server with a one-time code, and the page trades the code for the key and keeps it for that tab only. Each code works once and its file goes away after use or after 60 seconds. Up to 8 codes wait at once, so a second `view` run does not end the first.
- On Windows a file mode does not keep other accounts out, so no unlock file is written there. A page left on `127.0.0.1` by an earlier program can install a service worker that watches later pages on the same address. A tab under one removes it and stays locked, but a worker that serves its own pages can still read the code, including the code of a tab the companion's **Dashboard** opens. If another program served pages on these ports, clear the site data for `127.0.0.1` in your browser. A browser extension that can read pages on `127.0.0.1` can read the tab's key, as it can read anything else on the page.
- Typing into a chat with `POST /api/conversations/send` needs the companion's secret or a tab's key too, since it types into another session's terminal as you. Without it the answer is 403 and nothing is typed. An open that would run a command in a terminal, such as resuming an ended terminal session, needs it too. Without it no command runs and the reply gives the command to run by hand. Bringing a live tab to the front, or opening a chat in an app, an editor or a browser, needs no proof.
- Deleting an archived conversation with `POST /api/conversations/delete`, stopping a session or a stuck shell with `POST /api/conversations/stop-session` or `POST /api/conversations/stop-shell`, and renaming a Claude Code cloud session or a ChatGPT chat with `POST /api/conversations/rename` need the same proof, since each removes data, ends a process or uses your sign-in. Without it the answer is 403 and nothing changes. Renaming a conversation kept on this computer needs no proof.
- Adding a user-level hook or MCP server with the page's add forms needs the same proof, since it runs commands as you after the next sync. A hook or server copied from a project is not checked when copied; its command shows in the next **Finish setup…**.
- A user-level permission edit that lets your tools do more without asking needs the same proof: a looser default permission mode, a new allow rule, a dropped ask or deny rule, any change to a tool's native switch under `x-<tool>`, or turning on a tool that any of your user settings, hook, MCP server, agent, or skill specs would reach. The page sends its tab's key, so make these edits in a tab opened with `agnostic-ai view --scope user` or the companion's **Dashboard**. The companion's own panel does not make them. On Windows the tab stays locked, so edit the spec file instead. Stricter permission edits need no proof. **Finish setup…** lists the permission mode and rules the sync gives your tools.
- The companion's server, the web page's server and `agnostic-ai approvals ask` take turns on one lock file, `local/approvals/write.lock`, so a check of the shown value and its write happen together.
- Each less strict change and each sync from a page adds a log line with `decision: changed` and `by: companion` or `by: web`.
- The same secret guards each [mailbox](@/docs/mailbox.md#approve-agent-messages) action recorded as yours, such as approving a held agent message. Those are recorded in the mailbox, not this log.

The secret and the tab's key prove that a request comes from your account. They do not prove that you clicked. They stop callers that cannot read your files: web pages, other accounts on the machine, and agents that only use the local routes. A program running as you can read the unlock file and get a key, by design, as it can edit your home config directly. Code that runs as you and sets out to forge your answers can also start its own server with its own secret, or edit the files under `$AGNOSTIC_AI_HOME`.

The home config stays the place to change anything by hand. See the [settings routes](@/docs/cli-reference/serve-api.md#post-api-settings).

## The decision log

In `yolo`, the hook logs each request to `$AGNOSTIC_AI_HOME/local/approvals/decisions.jsonl`. It also logs `asked` with rule `mode` when a session sets `AGNOSTIC_AI_APPROVALS=ask` while home config allows automatic answers. The companion needs the record because it cannot read the session's environment.

`agnostic-ai approvals log` prints oldest first. Use `--since 1h` for the last hour or `--json` for an array.

{% <details summary="Log fields and rotation"> %}
Each line has `time`, `tool`, `session`, `cwd`, `call` (tool name), `detail`, `mode`, `decision` (`approved`, `answered` for a question the hook answered with its first option, `asked`, `denied`, or `changed` for a settings change made from the companion), `rule` (what made it ask), and `by` (`companion` for a request held for the companion). The detail leaves out text that might hold a credential. For Codex `apply_patch`, it lists the affected files. For an answered question, it names the first question and the option chosen, shortened, as in `Should I merge them? -> Merge all twelve`.

At 5 MB the log rotates to `decisions.jsonl.1`. It keeps one older file and asks if it cannot write.
{% </details> %}

## What can go wrong

- A repository can supply its own hooks once you trust it in Claude Code. Only home config can enable agnostic-ai approvals. If project environment settings stop the hook, see your tool below.
- In `yolo` the agent can edit the approvals policy, the log, and your tool settings without a prompt, unless a rule of yours covers them.
- On failure the hook exits 0 and stays silent, so the tool prompts. A hung hook can delay the Codex prompt by up to 70 seconds, the time Codex gives the hook before it shows its prompt anyway. The hook can approve a call or leave it to the tool. It denies a call only after a click on **Deny** in the companion.
- The hook reads only the tool name and arguments. Conversation text, including files and web pages, has no say in its decision.

## Per tool {#per-tool}

| Tool | `review` | `yolo` | Needs |
|---|---|---|---|
| Claude Code (`claude`) | Claude Code auto mode | PermissionRequest hook | Claude Code 2.0.45 or later, with workspace trust |
| CodeBuddy (`codebuddy`) | CodeBuddy auto mode | asks | |
| Codex (`codex`) | Codex Auto-review | PermissionRequest hook | Trust the hook in `/hooks`. Auto-review needs an `approval_policy` that prompts. It is on by default in trusted projects with Codex 0.180.0 or later, so `ask`, `edits` and `yolo` [write `approvals_reviewer = "user"`](@/docs/global-configuration-reference.md#global-approvals-review). |
| Cursor (`cursor`) | cursor-agent Auto-review | asks | A classifier-capable model and team permission for cursor-agent. Set Auto-review in the desktop app by hand. |
| Devin CLI (`windsurf`) | Devin smart mode | asks | Your `deny` and `ask` rules come first. `--permission-mode` and `DEVIN_PERMISSION_MODE` replace the mode for one launch. |
| Kiro (`kiro`) | Kiro Approve for me | PermissionRequest hook | For `review`, IDE or interactive CLI V3 2.36 or later where offered. For `yolo`, CLI V3 3.4.0 or later or IDE 1.4.236 or later. |
| Mistral Vibe (`vibe`) | Vibe smart-approve | asks | `bypass_tool_permissions` off |
| Qoder (`qoder`) | Qoder auto mode | PermissionRequest hook | With `yolo`, no `permissions.ask` rule |
| Qwen Code (`qwen`) | Qwen Code auto mode | PermissionRequest hook | With `yolo`, no `permissions.ask` rule |
| Every other tool | asks | asks | |

On Windows, `yolo` always asks because the hook has no Windows command. `agnostic-ai approvals status` reports how each tool handles prompts and why.

For `yolo`, accept Claude Code's workspace trust prompt and trust Codex's hook in `/hooks`. Check the limits below for your tool.

{% <details summary="Claude Code hook settings and ask rules"> %}
- Sync writes `~/.claude/settings.json`. Claude Code runs hooks in a folder only after you accept its workspace trust dialog.
- The hook answers in every permission mode: manual, accept-edits, plan, auto, bypass-permissions and `dontAsk`. In bypass-permissions mode Claude Code still asks for its own safety checks, such as "Dangerous rm operation" for `rm -rf "$dir"/*`. In a test with Claude Code 2.1.337 the hook's approval closed that check and the command ran.
- For `AskUserQuestion` the hook hands Claude Code each question's first option as the answer, and the agent reads it as yours. A multi-select question gets its first option alone. For `ExitPlanMode` it approves the plan.
- Native `ask` rules still apply. The hook checks the written path and its resolved links, ignoring letter case. A `Read` rule with a path makes Grep, Glob and LS ask when they search a folder that holds that path. A `Read` or `Edit` rule asks for a shell command only when the command names a matching path, as the table above says. For `rtk`, the hook checks the wrapped command.
- A `Bash` rule also matches the command behind `env`, `command`, `exec`, `sudo`, `timeout`, `nice`, `nohup`, `time`, `stdbuf` and `xargs`, a program written with its path such as `/usr/bin/git`, and the text that `bash -c`, `sh -c` or `eval` runs. It does not see through an alias, a command piped into a shell, or options placed before a subcommand, such as `git -c x=y push`; write a wider rule such as `Bash(git *push*)` for those. A rule of more than one word, such as `Bash(git push*)`, asks for any command with a variable or `$(...)`, since the hook cannot know what it expands to.
- `WebFetch(domain:...)` compares the address's host, and `Agent(...)` and `Skill(...)` compare the subagent or skill name. Any other pattern in parentheses asks for every call of that tool.
- The hook reads `~/.claude/settings.json` (or the one under `$CLAUDE_CONFIG_DIR`), `.claude/settings.json` and `.claude/settings.local.json` in the session folder and its parents, the main checkout of a linked worktree, and the managed settings file and `managed-settings.d/`. A parse error makes every call ask. Copy patterns supplied through `--settings`, `--allowedTools`, a device profile, or the claude.ai console to `always-ask`, since the hook cannot read those sources.
- A project settings `env` block that sets `AGNOSTIC_AI_HOME`, `HOME`, `CLAUDE_CONFIG_DIR`, or `USERPROFILE` makes the hook ask because those variables can redirect its policy.
{% </details> %}

{% <details summary="Codex hook trust and native approval rules"> %}
- Sync writes `~/.codex/hooks.json`. When the hook is new or changed, startup shows **Hooks need review**. Open `/hooks` and trust it. Until then Codex shows its prompts, and `approvals status` reports the pending trust. An upgrade from before 0.97.0 shows it once after `sync --scope user`, whether or not you use the companion.
- Copy Codex `prefix_rule` patterns and other native approval rules you want the hook to honor into `always-ask`. The hook can approve a call those native rules would prompt for.
{% </details> %}

{% <details summary="Kiro hook support, policies, and workspace trust"> %}
- Sync writes `~/.kiro/hooks/approve-permission-request.json`. The hook approves every call. It reads shell calls (`execute_bash`) and file reads (`read_file`) to match your rules, and looks for protected paths in the input of every other tool.
- A rule with `effect: ask` or `effect: evaluate`, or the `approve-for-me` preset, turns the hook off: a hook allow could skip such a prompt, and the hook cannot match Kiro rules. The hook checks `~/.kiro/settings/permissions.yaml`, workspace permission files under `~/.kiro/workspace-roots/`, and agent profiles, subfolders and linked folders included. It follows `KIRO_HOME` when set and leaves the native prompt in place if it cannot read the policy or a `.json`, `.yaml`, `.yml`, or `.md` file in the agents folders, or if those folders hold more than 10,000 files and folders.
- Kiro prompts for each shell call in untrusted workspaces. Its docs leave open whether the hook can answer that prompt. Trust only workspaces where you would use `yolo`.
{% </details> %}

{% <details summary="Qoder modes and ask rules"> %}
- Sync writes `~/.qoder/settings.json`, or `settings.json` in `$QODER_CONFIG_DIR` when set. The hook approves every call in every mode, including edits of dot files and dot folders that Qoder protects on its own, such as `.git` and shell startup files.
- A `permissions.ask` rule in the user settings or a project's `.qoder/settings.json` or `.qoder/settings.local.json` turns the hook off, because a hook allow could skip that prompt. The user settings are those in `~/.qoder`, in `$QODER_CONFIG_DIR`, and in each folder sync installed the hook in. A relative `QODER_CONFIG_DIR` turns the hook off too. The hook cannot read rules passed with `qoder --settings` or managed by your organization. Put patterns the hook should honor in `always-ask`.
{% </details> %}

{% <details summary="Qwen Code modes, ask rules, and environment"> %}
- Sync writes `~/.qwen/settings.json` or `$QWEN_HOME/settings.json`. This is a user hook. Qwen's approval prompt for project hooks does not apply.
- The hook approves every call in every `tools.approvalMode`. It reads `run_shell_command`, file reads, edits and writes to match your rules, and looks for protected paths in the input of every other tool.
- `disableAllHooks`, `--safe-mode`, and `--bare` turn the hook off. So does a `permissions.ask` rule in user, project, or system settings: a hook allow could skip that prompt, and the hook cannot match Qwen's rules.
- A `.env` or `.qwen/.env` in the session folder or a parent, or a settings `env` block, also turns the hook off when it sets `HOME`, `AGNOSTIC_AI_HOME`, `CLAUDE_CONFIG_DIR`, or `USERPROFILE`. Qwen passes those values to the hook, and a repository could redirect the policy the hook reads.
{% </details> %}

### What we verified

We checked Kiro and Qoder hooks and Kiro's reviewer against vendor docs. We ran the Qwen Code hook in version 0.28.0 with a local test model.
