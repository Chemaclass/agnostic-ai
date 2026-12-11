+++
title = "Cursor native reference"
description = "Native field mappings, config keys, and import coverage for cursor."
weight = 41

[extra]
nav_title = "Cursor reference"
group = "Reference"
+++

# Cursor native reference

Start with the [Cursor setup](@/docs/targets/cursor.md).

## Native mappings


### Rules

`alwaysApply: true`, or `false` when the spec sets `globs` without `alwaysApply`.

- A catch-all such as `**/*` stays always-on (override in frontmatter). An always-apply rule omits `globs`.
- A non-always rule without `globs` falls back to the `paths` list (comma-joined).
- With neither, `globs` is omitted, so Cursor treats the rule as "Apply Intelligently" (description-driven) or "Apply Manually".

### Per-file check

`agnostic-ai explain --file <path> --target cursor` checks each planned `.mdc` rule and every `AGENTS.md` Cursor reads against one file, using the [Rules](https://cursor.com/docs/rules) matrix.

### Agents

[Cursor subagents](https://cursor.com/docs/subagents.md) (Cursor 2.4+). Frontmatter has `name`, `description`, and any declared `model`, `readonly`, and `is_background`. The portable `background` is written as `is_background`, and an `is_background` the spec sets wins. The body is the system prompt.

- Cursor has no `tools` field, so sync drops a `tools` list with a sync note. Use `readonly: true` instead.
- Cursor has no effort field, so a portable `effort` raises a sync note. Put it in the model id: `model: {cursor: "claude-opus-5[effort=high]"}`. See [per-target `model` and `effort`](@/docs/spec-format/agents.md#per-target-model-and-effort).

### Commands

Markdown files under `.cursor/commands/`, body as the prompt. Cursor no longer documents this path; see its [migrate commands to skills](https://cursor.com/help/customization/skills.md) FAQ.

### Old copies

Sync removes older flattened `.mdc`, agent-as-command, and `skill-<name>.mdc` files.

### Skills

`.cursor/skills/<name>/SKILL.md`, the [Agent Skills](https://cursor.com/docs/skills.md) layout (Cursor 2.4+), bundled files copied unchanged.

- Frontmatter has `name`, `description`, and any declared `paths`, `disable-model-invocation`, `icon`, `color`, and `metadata`. `icon` and `color` style the badge when the skill backs a [Custom Mode](https://cursor.com/docs/agent/prompting.md#custom-modes).
- A directory scope from the source folder moves the folder under that directory.
- Cursor loads skills only from the workspace it opens, so a skill's `workspaces` list adds a `<dir>/.cursor/skills/<name>/` copy per directory, beside the root copy.
- Skill `model` and `effort` are omitted with a sync note when a value resolves for Cursor.

### Review

[Bugbot](https://cursor.com/docs/bugbot) files, root `.cursor/BUGBOT.md` for specs with no directory scope and `<scope>/.cursor/BUGBOT.md` for scoped ones.

- Same-scope specs are joined into one file.
- [Rule limits](https://cursor.com/docs/bugbot#rule-limits): Bugbot truncates each BUGBOT.md at 30,000 characters and caps one review's rules at 100,000 in total.
- agnostic-ai never truncates. An over-cap file is written in full, with a sync note. The size counts the whole file, header included, so several small specs joined can pass the cap. Split the review across sibling scopes.
- `sync` also notes a scope whose chain (the scope and its parent directories) passes 100,000 characters. Team and repository rules share that budget, so a shorter chain can still lose rules. To see what Bugbot dropped, run `bugbot run verbose=true` or `cursor review verbose=true` on a pull request.

### Environment

`.cursor/environment.json` for [Cloud Agent setup](https://cursor.com/docs/cloud-agent/setup).

- Native keys pass through as written, and specs merge by top-level key. Use `x-cursor.name` for the Cloud Agent environment name. See the [environment fields](@/docs/spec-format/environments.md#cloud-requirements) for portable setup.
- `allowed-domains` supplies `egressAllowlist` unless a native allowlist is present. `doctor environment` lists the variable and secret names to enter in the UI.
- `setup` and `setup-windows` go to `.cursor/worktrees.json` as `setup-worktree` (every OS) and `setup-worktree-windows` (Windows only) ([worktrees](https://cursor.com/docs/configuration/worktrees)).
- A script path, which Cursor resolves from `.cursor/`, or a unix-only `setup-worktree-unix`, goes under `x-cursor:` with its native key, such as `setup-worktree-unix: setup.sh`.

### Ignore

`.cursorignore` (gitignore syntax). Specs are joined into one file.

### Hooks

[Cursor Hooks](https://cursor.com/docs/hooks) in a managed `.cursor/hooks.json` (`version` + per-event arrays). With `builtins: [memory]`, a `sessionStart` hook adds the [shared memory](@/docs/memory.md) index to the session.

- A `type: prompt` hook writes `prompt` and optional `model`. Command and prompt hooks keep `timeout`, `loop_limit` (including `null`), `failClosed`, and `matcher`.
- camelCase event names (`beforeShellExecution`, `afterFileEdit`, ...) pass through. `validate` flags unknown ones.
- A hook on an event `.cursor/hooks.json` does not take, such as Claude Code's `PreToolUse`, is left out of that file, and `sync --scope user` leaves it out of `~/.cursor/hooks.json` too. Cursor maps Claude Code names only in Claude Code's own settings files ([third-party hooks](https://cursor.com/docs/reference/third-party-hooks)). Sync prints a note, or stops with `on-unsupported: error`, `lint` raises [LINT070](@/docs/cli-reference/lint-codes.md), and `hook run --expect` fails unless Claude Code also gets the hook, since Cursor runs that copy. Write a [portable](@/docs/spec-format/hook-reference.md#portable-events) `on:` event or set `x-cursor.event`.
- Fifteen events take a `matcher`: `preToolUse`, `postToolUse`, `postToolUseFailure` (tool name), `subagentStart`, `subagentStop` (subagent type), `beforeShellExecution`, `afterShellExecution` (full command string), `beforeReadFile`, `afterFileEdit` (tool name), and `beforeTabFileRead`, `afterTabFileEdit`, `beforeSubmitPrompt`, `stop`, `afterAgentResponse`, `afterAgentThought` (one fixed value each). `lint` flags a matcher on any other event, except `beforeMCPExecution` and `afterMCPExecution`.
- When a command hook exists, or Cursor runs the Claude Code copy of a hook sync leaves out, sync adds a `sessionStart` hook that prints `{"env":{"AGNOSTIC_AI_TARGET":"cursor"}}`. Cursor passes that `env` to every later hook in the session, including loaded Claude Code hooks, and on Windows too. `sessionStart` hooks, and any hook that fires before this one returns, do not see the variable. See [which target ran a hook](@/docs/spec-format/hook-reference.md#hook-target).
- A hook has only `command`, run through `$SHELL -c` (PowerShell on Windows). A spec's `args` fold into `command`, each in single quotes (`node 'guard.js'`).
- A [portable](@/docs/spec-format/hook-reference.md#portable-events) `before-tool` hook lands on `preToolUse` and a `prompt-submit` hook on `beforeSubmitPrompt`, each through `.cursor/hooks/agnostic-ai-portable-hook.sh`. Exit 2 becomes a deny reply with stderr as the message, and exit 0 an allow reply. `session-start` and `session-end` land on `sessionStart` and `sessionEnd`. `sync --scope user` writes the wrapper to `~/.cursor/hooks/`.

### MCP

`.cursor/mcp.json` under `mcpServers`. Each sync replaces the whole file from MCP specs. Sync stops before it replaces a file it did not write that names a server no spec has: run `agnostic-ai import cursor` to keep the servers, or `agnostic-ai sync --backup` to replace the file and keep it as `.cursor/mcp.json.bak`. After import, the first sync keeps the file as `.cursor/mcp.json.bak` (see [hand edits](@/docs/cli-reference/sync.md#hand-edits)). Cursor-only fields ([cursor.com/docs/mcp](https://cursor.com/docs/mcp.md)):

- A stdio server accepts `envFile`, a path to an env file with extra variables.
- A `${NAME}` reference in `env`, `headers`, `url`, or `args` is written as Cursor's `${env:NAME}`; `${workspaceFolder}` and Cursor's other variables stay as written. See [environment references](@/docs/spec-format/mcps.md#environment-references).
- A remote (`url`) server accepts a static-OAuth `auth`, `{CLIENT_ID, CLIENT_SECRET, scopes}` with `CLIENT_ID` required, for providers without OAuth Dynamic Client Registration.
- A stdio server carries an explicit `"type": "stdio"`, which Cursor requires.
- A `roots` list passes through, though Cursor documents no per-server `roots` key.
- `disabled: true` has no effect here; see [`disabled` support by target](@/docs/spec-format/mcps-reference.md#disabled-support-by-target).

<details>
<summary>Hook args with apostrophes or spaces</summary>

PowerShell reads that quoting the same way unless an arg has an apostrophe. A command path with a space is quoted too, and PowerShell does not run it. Use a shell-form `command` in those cases.

</details>

### Third-party reads

The **Include Third-Party Plugins, Skills, and Other Configs** setting (Cursor Settings → Agents → Third-Party Imports, [on by default](https://cursor.com/docs/reference/third-party-hooks.md)) turns on Claude and Codex compatibility reads. Turn it off to stop those reads, or give the spec a single `target:`. Cursor reads `.agents/skills/` (written by `codex`) either way.

- **Skills** ([docs](https://cursor.com/docs/skills.md)): Native project roots are `.cursor/skills/` and `.agents/skills/`. Compatibility roots include `.claude/skills/`, `.codex/skills/`, and their home equivalents. Cursor does not document which root wins on a duplicate.
- **Subagents** ([docs](https://cursor.com/docs/subagents.md)): Cursor reads `.claude/agents/` and `.grok/agents/` (current project only) beside `.cursor/agents/`. On a name clash, `.cursor/` wins. Cursor no longer lists `.codex/agents/`.
- **Hooks** ([docs](https://cursor.com/docs/reference/third-party-hooks.md)): Cursor merges seven hook sources, including `.cursor/hooks.json` and `.claude/settings.json`, runs every matching hook, and maps Claude event names to Cursor ones. A repo syncing `claude` and `cursor` runs every hook twice, except a portable hook, whose Claude Code copy exits under Cursor ([details](@/docs/spec-format/hook-reference.md#claude-settings-copies)). The setting is the only way to stop the rest.
- **Hook `args`**: Cursor's third-party hooks docs do not list `args`, so a claude hook spec with `args` may run as a bare interpreter that reads the JSON event data as its program. `sync` notes this when `claude` runs and `cursor` is configured. Use a shell-form `command`, or turn off the setting.


## Config keys

| Key | Default |
|---|---|
| `outputs.cursor.rules-dir` | `.cursor/rules` |
| `outputs.cursor.agents-dir` | `.cursor/agents` |
| `outputs.cursor.skills-dir` | `.cursor/skills` |
| `outputs.cursor.commands-dir` | `.cursor/commands` |
| `outputs.cursor.mcp-file` | `.cursor/mcp.json` |
| `outputs.cursor.review-file` | `BUGBOT.md` |
| `outputs.cursor.environment-file` | `.cursor/environment.json` |
| `outputs.cursor.ignore-file` | `.cursorignore` |
| `outputs.cursor.hooks-file` | `.cursor/hooks.json` |

## Permissions

A settings spec's portable `allow` and `deny` lists become Cursor CLI rules in `permissions.allow` and `permissions.deny` of `.cursor/cli.json`, beside the protected-path rules. Sync writes only spellings the legacy `cursor-agent` permissions page documented before it moved to Grok Build (no vendor page lists them now, so there is no link), and never widens a rule. Last checked with cursor-agent 2026.12.04, where a `Shell(rm)` deny rule blocked `rm -f x`; allow rules and the `Read` and `Write` rules were not run. The rules guard the Cursor CLI only, not the IDE agent.

`approvals` set to `review` for Cursor makes `sync --scope user` write `approvalMode: "auto-review"` to cursor-agent's `cli-config.json`. It reaches `cursor-agent` only; set Auto-review in the desktop app by hand. See [review through the tool's own reviewer](@/docs/global-configuration-reference.md#global-approvals-review).

| Portable rule | Cursor rule | Notes |
|---|---|---|
| `Bash(git:*)`, `Bash(git *)` | `Shell(git)` | One command word only. `Shell(git)` covers bare `git` too. |
| `Read(<path>)` | `Read(<path>)` | `/path` loses its `/`, since Cursor scopes a relative path to the workspace. `//path` becomes the absolute `/path`. On `deny`, a path with no `*` or `?` also gets `Read(<path>/**)`. |
| `Edit(<path>)`, `Write(<path>)` | `Write(<path>)` | Same path rules as `Read`. |
| `WebFetch(domain:<host>)` | `WebFetch(<host>)` | An exact host, `*.host`, or `*`. |
| `mcp__<server>__<tool>` | `Mcp(<server>:<tool>)` | `mcp__<server>` becomes `Mcp(<server>:*)`. On `deny` only, `mcp__*` becomes `Mcp(*:*)` and `mcp__*__<tool>` becomes `Mcp(*:<tool>)`. |

Sync omits these rules:

- A multi-word command such as `Bash(go test:*)` or `Bash(git push:*)`. `Shell` takes one command word, and `Shell(go)` would cover every `go` command.
- An exact command such as `Bash(ls)` or `Bash(rm)`, since `Shell(rm)` also matches `rm` with arguments.
- A path starting with `~` or `!`, or using `[]`, `{}`, or `\`.
- A `WebFetch` host with a path, a port, or a wildcard other than a leading `*.`.
- `ask` rules. The CLI has no ask list and already prompts before a call no `allow` rule covers.
- Other tools, such as `WebSearch`, `Grep`, or a bare `Bash`.

A dropped `allow` rule raises a sync note. A dropped `deny` rule loosens the policy, so sync names each one: `deny rule not enforced on cursor: Bash(git push:*)`. Block those with a [Cursor hook](https://cursor.com/docs/hooks) on `beforeShellExecution`.

Cursor does not say how `Shell` matches a chained command such as `git status && rm -rf build`, or a pipe. Claude Code checks each subcommand of a chain, so an `allow` rule may approve more in the Cursor CLI.

A relative path means the current directory in Claude Code and the workspace in Cursor.

Sync removes rules you delete from a spec and keeps rules you wrote in `cli.json`. It writes both lists in the `permissions` object because Cursor CLI requires both. When no rules remain, sync removes the file if it created it.

With `memory.personal: repo`, sync also allows writes to the [personal memory folder](@/docs/memory.md#one-store-per-repository). If the folder path contains pattern characters such as parentheses, sync skips the rule and reports why. Move `AGNOSTIC_AI_HOME` or set `memory.personal: checkout`.

## Import

`agnostic-ai import cursor` reads:

| Source | Becomes |
|--------|---------|
| `.cursor/rules/<name>.mdc` | `<rules>/<name>.md`, frontmatter kept as written |
| `.cursor/rules/<sub>/<name>.mdc` | `<rules>/<sub>/<name>.md` |
| `.cursorrules` | `<rules>/cursorrules.md` with `alwaysApply: true` |
| (no `name:` in frontmatter) | `name:` added from the filename |
| `.cursor/agents/<name>.md` | `<agents>/<name>.md`, generated header stripped |
| `.cursor/skills/<name>/` and `.agents/skills/<name>/` | `<skills>/<name>/`, full folder and all its files, SKILL.md merged onto the existing spec |
| `.cursor/commands/<name>.md` | `<commands>/<name>.md`, generated header stripped |
| `.cursor/mcp.json` | `<mcps>/<name>.yaml`, one per `mcpServers` entry |
| `.cursor/BUGBOT.md` | `<reviews>/review.md` |
| `<scope>/.cursor/BUGBOT.md` | `<reviews>/<scope-slug>.md` with `scope: <scope>`, such as `services-api.md` for `services/api` |

Import skips a `BUGBOT.md` that sync wrote.

Sync never writes `.cursorrules`, so import leaves it in place, and Cursor reads both it and the rule sync writes from it. Delete it after import.

Both skill directories are project-level, at the root and in nested subdirectories. The nesting becomes the spec scope. `.cursor/skills` wins a same-name clash at the same scope.

- Cursor writes no `argument-hint` or `allowed-tools` on a skill, so import leaves both on the spec.
- Keys Cursor does write, such as a skill's `icon` or an agent's `model`, follow the native file.
- A rule's frontmatter comes from the `.mdc` alone, so widening `globs` to `**/*` unscopes the spec.
- A rule with neither `alwaysApply` nor `globs` gets `alwaysApply: false`, since Cursor does not load it on every request. A rule scoped to a directory gets no flag; it already loads only there.

`import cursor` also reads environment files:

- A hand-written `worktrees.json` becomes `environments/worktree.yaml`, mapped the same way sync writes it.
- A hand-written `environment.json` (comments allowed) becomes `environments/cursor.yaml`, preserving its native name under `x-cursor.name` and turning `//` comments into YAML comments. A file that sets a key the spec reads itself, such as `setup`, stays as written with a note.
