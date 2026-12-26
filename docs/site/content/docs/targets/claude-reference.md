+++
title = "Claude Code native reference"
description = "Native field mappings, output overrides, and import coverage for claude."
weight = 11

[extra]
nav_title = "Claude Code reference"
group = "Reference"
+++

# Claude Code native reference

Start with the [Claude Code setup](@/docs/targets/claude.md). For home configuration and ownership, see [user configuration](@/docs/global-configuration.md).

## Rules and instruction loading

Claude Code reads `.claude/rules/**/*.md` natively. Sync translates `globs` or `paths` into `paths:` frontmatter and removes portable activation keys. A comma-separated string produces one pattern per entry.

A directory scope and file patterns add together: `scope: src/a` with `globs: tests/a/**` covers both directories. Omit `scope` for a file-only filter, and keep the source outside a folder that implies scope.

`CLAUDE.md` carries the shared instructions. When another target writes an identical root `AGENTS.md`, Claude's file imports it with `@AGENTS.md`, plus Claude-only text. Sync keeps a full copy if a rules appendix or target-specific text would make the files differ. If the existing Claude file already imports `AGENTS.md`, sync can keep that layout without another target.

A session started in a subfolder treats the root `@AGENTS.md` as an outside import. Interactive sessions ask once; non-interactive `claude -p` skips it. Use [explain](@/docs/cli-reference/inspect.md#explain-a-source-file) to inspect planned files, then confirm native loading in that working directory.

Legacy `rules-mode: import` is for versions without native rules loading. `rules-file: CLAUDE.md` joins rule bodies there; another `rules-file` path gets an import from `CLAUDE.md`.

## Agents, skills, and commands

| Source field | Claude Code output |
|---|---|
| Skill `x-claude` | Native skill frontmatter; overrides portable fields |
| Skill `model`, `effort` | Single value or per-target map |
| Command body | `.claude/commands/<name>.md`, invoked as `/<name>` |
| Agent frontmatter | Passed through, including resolved `model` and `effort` |
| Agent `readonly: true` | `disallowedTools: Write, Edit, NotebookEdit`; Bash stays allowed |

A declared `disallowedTools` or `x-claude.disallowedTools` wins over `readonly`. A null override omits it. Claude Code skips names starting with `-` or containing `:`; sync rejects them before writing, including names from `x-claude`.

Claude Code 2.1.340 or later skips project agents, skills, and commands when their YAML frontmatter exceeds 64 KB (65,536 bytes) per file. Sync writes the file, reports the size, and leaves it out of the list of files Claude Code reads. This check skips user-level files. Shorten the frontmatter or move detail into the body. [Claude Code changelog](https://github.com/anthropics/claude-code/blob/v2.1.340/CHANGELOG.md#21340).

For user-level agents and user settings, see [user configuration](@/docs/global-configuration.md).

## Hook mappings

Hooks merge into `.claude/settings.json`. See the [native hook reference](https://code.claude.com/docs/en/hooks) for event names and payloads, and [portable hooks](@/docs/spec-format/hook-reference.md#portable-events) for shared events.

| Handler | Fields |
|---|---|
| Command | `command`; `args` selects exec form; command lists become separate handlers |
| HTTP | `url`, optional `headers`, `allowedEnvVars` |
| MCP tool | `server`, `tool`, optional `input` |
| Prompt | `prompt`, optional `model`, `continueOnBlock` |

Handlers keep `timeout`, `statusMessage`, `if`, and `once`. `args`, `async`, `asyncRewake`, and `shell` are command-only. `once` has no effect in settings hooks; Claude Code honors it only in skill frontmatter. Experimental agent handlers are not emitted.

Claude Code runs some handlers only on some events. Prompt handlers run on tool, permission, `UserPromptSubmit`, `UserPromptExpansion`, `Stop`, `SubagentStop`, `TaskCreated`, `TaskCompleted`, and `TeammateIdle` events. HTTP handlers run everywhere except `SessionStart` and `Setup`. MCP tool handlers never run on `Setup`. `if` works only on `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PermissionRequest`, `PermissionDenied`, and `PreSkillShellCommand`; on another event the hook never runs. `PreSkillShellCommand` (Claude Code 2.1.332 or later) runs before a shell command that a skill or command injects as it loads, matches `Bash` or `PowerShell`, and cannot run a prompt handler: Claude Code blocks every injected command such a hook matches. Sync still writes such a hook and prints a note. See the [hook types per event](https://code.claude.com/docs/en/hooks).

[`Interrupt`](https://code.claude.com/docs/en/hooks#interrupt) needs Claude Code 2.1.335 or later. It runs command, HTTP, and MCP-tool handlers when an interrupt ends the main turn. Match `user`, `session`, or `system` to select the interrupt source. Claude Code uses this event to observe the interrupt and ignores the hook's decision.

`failClosed: true` becomes `onFailure: "block"`. Command and HTTP handlers need Claude Code 2.1.295 or later. MCP-tool handlers (`mcp_tool`) need 2.1.328 or later. Use synchronous `PreToolUse` or `UserPromptSubmit` when a failed check must stop an action. Claude ignores this field for `Stop`, `SubagentStop`, `TaskCompleted`, `TeammateIdle`, and background command handlers (`async` or `asyncRewake`). Import keeps the MCP-tool value and other native values under `x-claude`. Portable `failClosed: true` wins. [Claude Code hook failures](https://code.claude.com/docs/en/hooks#block-the-action-when-a-hook-fails)

A hook spec can set `if`, `once`, `async`, `asyncRewake` and `shell` under `x-claude`, so only Claude Code gets them. A null there turns the portable value off. A hook with `decision: stdout` always runs in the foreground on every tool: it ignores `async`, `asyncRewake` and any `shell` override other than `bash`, since it blocks only as a foreground Bash handler.

With command hooks, sync sets `AGNOSTIC_AI_TARGET: claude` in settings `env`; an explicit settings value wins. When Cursor is also selected, a portable hook's Claude copy exits under Cursor to avoid running twice. Other compatibility reads need [cross-target checks](@/docs/target-behavior.md#spec-kind-behavior).

## MCP mappings

`.mcp.json` is rebuilt from MCP specs on every sync. Import hand-written servers before syncing.

Claude Code skips a server named `workspace`, `claude-in-chrome`, `computer-use`, `Claude Preview`, or `Claude Browser`, and does not load a skill or command named `anthropic-skills`, or one named `computer-use` on a Mac with computer use on. Sync writes them and prints a note.

| Transport | Native fields |
|---|---|
| Stdio | `command`, `args`, `env`; no `type` |
| Remote | `type`, `url`, `headers`; also `headersHelper` and `oauth` for HTTP, SSE, and WS |
| Either | `timeout` (milliseconds per tool call; values below 1000 ignored), `roots` |

### Stdio commands from subfolders

Claude Code can find the project's `.mcp.json` from a subfolder. It starts the server in the folder where you opened Claude Code. Open Claude Code at the project root when the executable or its inputs need relative paths from that root.

If the server can run from any working directory, use an absolute executable path. To share the spec across checkouts, set `PHEL_PROJECT_ROOT` to the absolute checkout path in the environment where you start Claude Code. Use the variable in the MCP spec.

```yaml
name: phel
type: stdio
command: "${PHEL_PROJECT_ROOT}/vendor/bin/phel"
args: [mcp]
```

Claude Code expands the variable when it loads `.mcp.json`. [MCP environment variable expansion](https://code.claude.com/docs/en/mcp#environment-variable-expansion-in-mcp-json)

`alwaysLoad`, `bareElicitationCapability` and `discoveryCache` preserve explicit true and false; `x-claude` overrides them. A `discoveryCache` that is not a boolean gets a note and is left out. `discoveryCache: false` keeps one server out of the MCP discovery cache (Claude Code 2.1.221 or later). They are Claude-only fields. See the [MCP reference](https://code.claude.com/docs/en/mcp) for their native behavior.

Remote OAuth keeps `clientId`, `callbackPort`, `authServerMetadataUrl`, and space-separated `scopes`. Sync never writes `oauth.clientSecret`; Claude Code keeps it in the system keychain.

`disabled: true` writes `disabledMcpjsonServers` in project settings. It requires the project `.mcp.json` path; a custom path fails. Sync records only its generated rejections in `.claude/.agnostic-ai-mcp-disabled.json` and removes the entry when re-enabled.

## Environment mappings

`install` registers a [cloud-only session hook](@/docs/spec-format/environments.md#claude-code-cloud-install).

`dev-commands` become `.claude/launch.json` preview servers: command splits into `runtimeExecutable` and `runtimeArgs`, `auto-port` becomes `autoPort`, and `cwd` stays project-relative. An entry with a `url` and no `command` becomes `{name, url}`, which attaches the preview to a server you already run. `x-claude.autoVerify` sets `autoVerify`. Import normalizes `${workspaceFolder}` paths and reads a URL-only configuration back as a dev command without `command`.

`setup` becomes `.claude/hooks/agnostic-ai-worktree-setup.sh`. Session, subagent, and EnterWorktree hooks run it once per new linked worktree, using Bash. Windows needs Git Bash. `x-claude.setup: false` omits them. Other environment fields have no Claude output and get a note. See [worktree setup](@/docs/spec-format/environments.md#claude-code-worktree-setup).

## Config keys

| Key | Default | Notes |
|---|---|---|
| `outputs.claude.dir` | `.claude` | |
| `outputs.claude.rules-dir` | `.claude/rules` | auto-loaded by Claude Code |
| `outputs.claude.rules-mode` | unset | set to `import` to wire `.claude/rules/*.md` into `CLAUDE.md` via `@`-imports; only for Claude Code versions without native rules loading |
| `outputs.claude.rules-file` | unset | legacy single-file layout, typically `CLAUDE.md`; any other path keeps `CLAUDE.md` and wires the file in with an `@`-import |
| `outputs.claude.commands-dir` | `.claude/commands` | |
| `outputs.claude.agents-dir` | `.claude/agents` | |
| `outputs.claude.skills-dir` | `.claude/skills` | |
| `outputs.claude.mcp-file` | `.mcp.json` | |
| `outputs.claude.settings` | | settings block for `.claude/settings.json` |

`import claude` and `agnostic-ai doctor` read the resolved paths, so a moved directory still imports and syncs back unchanged.

`dir` moves the whole tool directory: with `dir: vendor/.claude`, rules land in `vendor/.claude/rules/`, commands in `vendor/.claude/commands/`, and <code>{&#123;rules_dir}}</code> and other path variables resolve there. Per-kind keys override their own path. The next full sync removes old files as orphans. Claude Code auto-loads only a project-root `.claude/rules/`, so a moved rules directory needs `rules-mode: import`.

With `gitignore.enabled`, the managed `.gitignore` block also lists `/.claude/agent-memory-local/`, `/.claude/settings.local.json`, `/.claude/worktrees/`, and `/.claude/scheduled_tasks.lock`, following `outputs.claude.dir`. It omits `.claude/agent-memory/` (`memory: project`), which is shareable. Ignoring does not untrack: run `git rm -r --cached .claude/agent-memory-local` if that store is committed.

The block also goes into `.worktreeinclude`, so new worktrees start with the ignored outputs ([gitignore](@/docs/sync-settings.md#gitignore)). `gitignore.ignore-worktree-include: true` ignores the managed `.worktreeinclude` too; `gitignore.worktree-include: false` leaves it to you.

## Agent memory

A top-level `memory` key gives a subagent a directory that persists across sessions. Claude Code acts on it; support in other tools differs. See [agent memory fields](@/docs/spec-format/agents.md).

```yaml
---
name: code-reviewer
description: Reviews diffs for bugs and style.
memory: project
---
```

| Scope | Directory | Git |
|---|---|---|
| `user` | `~/.claude/agent-memory/<name>/` | outside the repository |
| `project` | `.claude/agent-memory/<name>/` | shareable; commit it if the team wants it shared |
| `local` | `.claude/agent-memory-local/<name>/` | do not commit |

Claude Code creates the directory on first use. Subagent memory is part of auto memory: with `autoMemoryEnabled` off or `CLAUDE_CODE_DISABLE_AUTO_MEMORY` set, the `memory` field has no effect. With auto memory on, Claude Code turns on Read, Write, and Edit for that agent so it can manage its memory files. Session auto memory (`~/.claude/projects/<project>/memory/`) is separate. Sync leaves it alone unless the [`memory` built-in](@/docs/memory.md#claude-code-s-own-memory) points it at the shared personal store. That needs auto memory on: with `autoMemoryEnabled` off or `CLAUDE_CODE_DISABLE_AUTO_MEMORY` set, Claude saves nothing there. See [shared memory](@/docs/memory.md).

## Claude settings

`sync --scope user --only claude` maps a home settings spec's `permissions.default-mode` to `permissions.defaultMode` in `~/.claude/settings.json`. It merges the home's `allow`, `ask`, and `deny` rules into the lists there. `import --scope user claude` copies user-level rules into the home. See [user-level settings and rule ownership](@/docs/global-configuration-reference.md#global-default-model-and-effort).

With no `permissions.default-mode` in a home settings spec, `approvals` set to `review` for Claude Code writes `permissions.defaultMode: "auto"` there instead. Claude Code takes auto mode only from user, managed, or command-line settings, never from a project file. See [review through the tool's own reviewer](@/docs/global-configuration-reference.md#global-approvals-review).

`outputs.claude.settings` declares `.claude/settings.json` keys directly. Layers, lowest first (a later layer wins):

1. Captured overlay (from `import claude`).
2. Agnostic `settings` specs (`.agnostic-ai/settings/`), the cross-tool source for `permissions`, `model`, and `effort`. `effort` lands as `effortLevel` when it is `low`, `medium`, `high`, or `xhigh`.
3. This `outputs.claude.settings` block.
4. The `hooks` block built from your hook specs.
5. An `x-claude` block on a settings spec.

Unset keys fall through to the layer below. `x-claude` merges: `x-claude.permissions.deny` adds to the translated deny list, and only single values such as `model` are replaced.

Set `x-claude.env` to a mapping of variable names to values. `validate` and `sync` report the spec path if the value has another shape. If sync reports that `env` in an existing settings file must be an object, correct the value in the named file.

Without a captured overlay, sync merges permission lists into the on-disk `settings.json` and records the rules it added in `.claude/.agnostic-ai-permissions.json`. The next sync removes those first, so a rule dropped from a spec, or moved from `allow` to `deny`, leaves the file. Hand-written and overlay rules stay. The first sync without a record keeps every rule and records the spec ones.

```yaml
outputs:
  claude:
    settings:
      attribution:
        commit: ""
        pr: ""
```


| Field | Type | Notes |
|-------|------|-------|
| `model` | string | Default model preference for new sessions. |
| `outputStyle` | string | One of the Claude Code output styles. |
| `apiKeyHelper` | string | Path to a script that prints an API key on stdout. |
| `cleanupPeriodDays` | integer | Days of conversation history to retain. |
| `bashOutputMaxChars` | integer | Inline command output limit before it spills to a file, up to 128000. Needs Claude Code v2.1.261 or later. |
| `taskOutputMaxChars` | integer | Retired, not written. Sync removes a copy an earlier sync wrote and prints a note; delete it from `agnostic-ai.yaml`. A copy in `.agnostic-ai/overlays/claude.settings.json` is yours: sync keeps it and names it in a note. |
| `attribution` | object | `commit` and `pr` set the attribution text for commits and pull requests; an empty string disables it. `sessionUrl` controls whether the session URL is included. |
| `includeCoAuthoredBy` | boolean | Deprecated. Use `attribution`; when both are present, `attribution` wins. |
| `enabledPlugins` | map of string to boolean | `plugin-id@marketplace-id` keys mapped to `true` to enable them. |
| `env` | map of strings | Environment variables exported into Claude sessions. |
| `statusLine` | object | `type`, `command`, and optional `padding`, `refreshInterval` (seconds, minimum 1), and `hideVimModeIndicator`. |
| `permissions` | object | `allow`, `deny`, `ask` lists of tool-pattern strings. |

Other settings survive import and sync through the overlay `agnostic-ai import claude` captures (`.agnostic-ai/overlays/claude.settings.json`). For a single value in both, this block wins. `permissions` `allow`/`deny`/`ask` lists combine across the overlay, `settings` specs, and this block.

Claude Code's `/skills` menu saves per-skill toggles as `skillOverrides` in `.claude/settings.local.json`. `agnostic-ai doctor` reports which synced skills this file, the shared `.claude/settings.json`, or user `~/.claude/settings.json` turns off. It names each file. `doctor --fix` offers to re-enable skills in `.claude/settings.local.json` only. See [Claude skill overrides](@/docs/cli-reference/doctor.md#claude-skill-overrides).

`agnostic-ai explain <skill>` lists the entries for a single skill by file. See [explain](@/docs/cli-reference/inspect.md#claude-skill-overrides). To set visibility for the team, put `skillOverrides` in `.agnostic-ai/overlays/claude.settings.json`. Sync writes it to `.claude/settings.json`.

Claude Code ignores the following keys or values in a project `.claude/settings.json`. Sync still writes them from `x-claude` and prints a note. `sync --scope user` also writes them, and notes the managed-only keys, which Claude Code ignores in `~/.claude/settings.json` too. Where a key shows a value, only that value is ignored. Scopes come from the [settings reference](https://code.claude.com/docs/en/settings-reference).

| Where Claude Code reads it | Keys |
|---|---|
| User settings (a home settings spec and `sync --scope user`) or managed settings | `appendPlugins`, `askUserQuestionTimeout`, `autoMode`, `axScreenReader`, `bashEditDiffEnabled: true`, `customHeadersHelper`, `desktopSessionCleanupPeriodDays`, `dialogExpiry`, `footerLinksRegexes`, `forceLoginGatewayUrl`, `modelPicker`, `pluginConfigs`, `prependPlugins`, `processWrapper`, `sandbox.allowAppleEvents`, `sandbox.allowNestedUserNamespaces: true`, `sandbox.allowNewRepositories`, `sandbox.credentials.allowPlaintextInject`, `sandbox.credentials.awsPairs`, `sandbox.credentials.preset`, `sandbox.credentials.sigv4`, `sandbox.filesystem.disabled`, `sandbox.network.strictAllowlist`, `sandbox.network.tlsTerminate`, `sandbox.ripgrep`, `skipAutoPermissionPrompt`, `skipDangerousModePermissionPrompt: true`, `spellcheck`, `sshConfigs`, `sshHostCommands`, `syncClaudeAiPlugins: false`, `syncClaudeAiSkills: false`, `useAutoModeDuringPlan: false`, `vimInsertModeRemaps` |
| User, managed or `--settings` only; `sync --scope user` does not write them | `permissions.denyInsteadOfPrompting` |
| User settings only (a home settings spec and `sync --scope user`) | `worktree.location` |
| Global config `~/.claude.json` only; Claude Code ignores them in `settings.json` | `autoConnectIde`, `autoInstallIdeExtension`, `claudeInChromeDefaultEnabled`, `copyFullResponse`, `copyOnSelect`, `defaultToAgentsView`, `diffTool`, `externalEditorContext`, `leftArrowOpensAgents`, `prStatusFooterEnabled`, `showNotificationPreviews` |
| Managed settings only | `allowAllClaudeAiMcps`, `allowClaudeInChromeWithManagedMcp`, `allowedAdminConsoleOrgUUIDs`, `allowedChannelPlugins`, `allowedProviders`, `allowManagedHooksOnly`, `allowManagedMcpServersOnly`, `allowManagedPermissionRulesOnly`, `allowMobileSimulatorToolsOutsideSandbox`, `allowNestedModelAccessUnderForceLogin`, `attributionProjectPolicy`, `availableModelsMatch`, `blockedMarketplaces`, `browserExternalPageTools`, `channelsEnabled`, `claudeMd`, `deniedModels`, `desktopMcpServersListScope`, `disableBrowserExternalNavigation`, `disableCommandPluginSources`, `disableDesktopLocalSessions`, `disableDirectMcpSkills`, `disableMobileSimulatorTools`, `disableRemotePreviewScripts`, `disableSideloadFlags`, `disableWindowsBashCommandSplit`, `enforceAnthropicSignIn`, `forceRemoteSettingsRefresh`, `gatewayInternalNetworks`, `inferenceIdpOidc`, `managedMcpServers`, `managedSourcesBehavior`, `modelPricing`, `parentSettingsBehavior`, `pluginSuggestionMarketplaces`, `pluginTrustMessage`, `policyHelper`, `requiredMaximumVersion`, `requiredMinimumVersion`, `sandbox.bwrapPath`, `sandbox.filesystem.allowManagedReadPathsOnly`, `sandbox.network.allowManagedDomainsOnly`, `sandbox.socatPath`, `sshHostAllowlist`, `strictKnownMarketplaces`, `strictPluginOnlyCustomization`, `wslInheritsWindowsSettings` |

`autoContinueAtUsageLimit` has a restrictive fallback: if user settings, `--settings`, and managed settings leave it unset, either value in project or local settings turns automatic continuation off. To enable it, use one of those trusted scopes ([setting reference](https://code.claude.com/docs/en/settings-reference#autocontinueatusagelimit)).

A project or local `bashEditDiffEnabled: true` cannot enable Bash change recording. A `false` there can turn it off unless a higher-precedence file sets `true` ([setting reference](https://code.claude.com/docs/en/settings-reference#basheditdiffenabled)).

## Import

`agnostic-ai import claude` reads the Claude Code files:

| Source | Becomes |
|--------|---------|
| `.claude/rules/**/*.md` (preferred) | `<rules>/<sub>/<name>.md` (unchanged copy) |
| `<dir>/.claude/rules/**/*.md` (nested) | one rule per file in `<rules>/`, limited to `<dir>`: each `paths` pattern gets the `<dir>/` prefix, and a file without `paths` gets `scope: <dir>`. A name already in use becomes `<dir>-<name>.md` |
| `CLAUDE.md` rules block written by `sync` | `<rules>/<name>.md` per rule (only when `.claude/rules/` is absent) |
| `CLAUDE.md` (any form) | `.agnostic-ai/AGNOSTIC_AI.md` (unchanged copy) |
| `AGENTS.md` or `.claude/AGENTS.md` | `.agnostic-ai/AGNOSTIC_AI.md` (only when no `CLAUDE.md` exists) |
| `CLAUDE.md` that imports `@AGENTS.md` | `.agnostic-ai/AGNOSTIC_AI.md`: the `AGENTS.md` text, then the rest of `CLAUDE.md` in a `::target claude` fence (no rules) |
| `<dir>/CLAUDE.md` (nested, hand-written) | one rule with the whole file and `scope: <dir>`, named after the scope: `api.md` for `services/api/`, or `services-api.md` when another scope also ends in `api` (only when `.claude/rules/` is absent) |
| `<dir>/CLAUDE.md` that imports `@AGENTS.md` | the same rule, with the `AGENTS.md` text, then the rest of `CLAUDE.md` in a `::target claude` fence. When `codex` imports in the same run, only the fenced text lands, as `<scope>-claude.md` |
| `.claude/agents/*.md` | `<agents>/<name>.md` (unchanged copy, except a Claude model name becomes `model: {claude: <name>}`) |
| `.claude/skills/<name>/SKILL.md` | `<skills>/<name>/SKILL.md` (`allowed-tools` moves under `x-claude:`) |
| `.claude/commands/*.md` | `<commands>/<name>.md` (`allowed-tools` moves under `x-claude:`) |
| `.claude/settings.json` hooks | `<hooks>/<event>[-<matcher>]-<command>.yaml`, such as `pretooluse-bash-exit-0.yaml`, with a `description` (HTTP, MCP-tool, and prompt handlers keep their native fields in separate specs; `target: claude` unless the hook can be shared, see below) |
| `.claude/settings.json` `permissions.allow`, `ask`, `deny` | `<settings>/permissions-claude.yaml` (a portable settings spec) |
| `.claude/settings.json` other non-hook keys | `.agnostic-ai/overlays/claude.settings.json` |
| `.mcp.json` (`mcpServers.<name>`) | `<mcps>/<name>.yaml` (one spec per server) |

**Instructions.** A hand-written `CLAUDE.md` imports whole, not split into rules, since each section would then load twice. When the root `.claude/rules/` exists (even empty), `CLAUDE.md` files become no rules. Import follows Claude Code's lookup order: `CLAUDE.md`, `.claude/CLAUDE.md`, `AGENTS.md`, `.claude/AGENTS.md`. Only one importer may slice the root `AGENTS.md`, so import skips it when `codex`, `amp`, `warp`, `crush`, `kiro`, or `opencode` imports too. Delete `.claude/CLAUDE.md` after the next sync, as import says, or Claude Code loads both it and the root file.

**Nested `CLAUDE.md`.** Sync writes nested rules to `.claude/rules/<dir>/`, so import tells you to delete each nested `CLAUDE.md` it read. `doctor --fix` deletes one still matching its rule and keeps one you edited. Once `.claude/rules/` holds a directory's scoped rules, `sync` itself deletes a nested `CLAUDE.md` that only imports `@AGENTS.md`. Any other line, or a `sync.unmanaged` entry, keeps the file. `sync --backup` keeps the deleted file as `CLAUDE.md.bak`; `revert` restores it.

**Nested `.claude/rules/`.** Claude Code reads a nested file's `paths` from the directory that holds `.claude`, so import writes them from the project root. It skips ignored directories, linked worktrees, submodules and files sync wrote. It names each file it read, so delete those after the next sync, or Claude Code loads the text twice. `doctor --fix` does not delete them.

**Agents, skills, commands.** `allowed-tools` moves under `x-claude:`, where `lint` accepts it and sync writes it back. Import quotes an unquoted skill description containing a colon followed by a space so the imported skill is valid YAML. An agent `model` naming a Claude model (an alias such as `opus` or `fable`, `inherit`, or a `claude-*` id) imports as `model: {claude: <name>}`, so other targets use their default; sync writes `model: <name>` back.

**Settings.** Import puts permission lists in a portable settings spec. `lint` checks it. Sync applies it across targets and reports unsupported permissions. Import skips rules already declared in another settings spec or in `outputs.claude.settings.permissions`. Add `target: claude` to keep the rules Claude-only. The overlay keeps other keys besides `hooks`, including `permissions.defaultMode`. Re-import after editing `settings.json` by hand.

Import skips a matcher group if any hook contains a credential in a command, argument, URL, header, `if` rule, status message, prompt, or MCP tool input, or names a Slack or Discord webhook. The warning names the event and field. The [setting value rule](@/docs/spec-format/mcp-import.md#setting-values) determines which headers and inputs contain credentials. Sync leaves the skipped group intact in `settings.json`. To manage it, add a hook spec under the Git-ignored `.agnostic-ai/local/hooks` directory.

`effortLevel` is the one key import moves out of the overlay. A valid value becomes `effort` in `<settings>/claude.yaml`, which every target syncs, unless another settings spec sets a different effort; then it goes under `x-claude.effortLevel`. A valid value a model tier in the settings specs already gives Claude Code leaves the overlay without being written anywhere. An invalid value stays in the overlay.

<details>
<summary>Unread files and rewritten paths</summary>

The import summary lists each unread file under `.claude/`, such as `.claude/templates/post.md`. Sync leaves them in place. A skill that reads one still finds it, but other tools get no copy.

Imported text naming a Claude path, such as `.claude/skills/style/SKILL.md`, now names its source, `.agnostic-ai/skills/style/SKILL.md`. An `@.claude/rules/<name>.md` line for an imported rule is dropped. Import reports each Claude path it leaves alone.

</details>

<details>
<summary>Portable imported hooks</summary>

An imported hook is pinned with `target: claude` unless every other configured target can check it and run it as written. Only Codex can check today. The hook must use an event Codex has, match only tools Codex reports (`Bash`, `apply_patch`, `Edit`, `Write`, `mcp__*`) or a `SessionStart` or compact source, use a command or `mcp_tool` handler, and not set `if`, `shell`, `once`, or `asyncRewake`. So in a `claude,codex` project a `PreToolUse` hook on `Bash` stays portable. With a tool that cannot check, such as `cursor`, every pin stays. The import summary explains each kept pin.

</details>


For enforcement boundaries, see [protected paths in Claude Code](@/docs/targets/claude.md#protected-paths).
