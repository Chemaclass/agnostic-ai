+++
title = "GitHub Copilot native reference"
description = "Native field mappings, config keys, and import coverage for copilot."
weight = 51

[extra]
nav_title = "GitHub Copilot reference"
group = "Reference"
+++

# GitHub Copilot native reference

Start with the [GitHub Copilot setup](@/docs/targets/copilot.md).

## Native mappings


### Instructions

`.github/copilot-instructions.md` holds the whole `AGNOSTIC_AI.md` body, even when another target writes a root `AGENTS.md`. Copilot Chat on GitHub.com, Visual Studio, and JetBrains, and code review in the IDEs, read that file and not `AGENTS.md` ([support by surface](https://docs.github.com/en/copilot/reference/custom-instructions-support)).

- VS Code chat, the cloud agent, and GitHub.com code review can also read `AGENTS.md`, so the shared body can load twice. When sync writes Copilot's native instructions file, it sets `chat.useAgentsMdFile: false` in `.vscode/settings.json` for VS Code's local agent in a trusted workspace. This also disables nested `AGENTS.md`; native `.instructions.md` files carry those rules instead.
- The context budget counts the native Copilot instructions file and, when enabled, the root `AGENTS.md`. It includes hand-written files a full sync keeps and counts a rule in a measured rules file once. For a configured external adapter, the estimate uses its last output on disk. The context report labels files measured this way as `instructions on disk`.
- Your explicit setting wins. A true value gets a double-load note. Sync removes its setting if you move Copilot instructions with `outputs.copilot.file`, remove Copilot, or remove the last `AGENTS.md` writer. Cloud and code-review surfaces have no such switch. See [support by surface](https://docs.github.com/en/copilot/reference/custom-instructions-support).

### Rules

A rule with `globs` or a folder scope (like `rules/backend/auth.md`) gets its own `.instructions.md` file with `applyTo`.

- Scope and patterns combine: `scope: src/a` with `globs: tests/a/**` writes `applyTo: src/a/**,tests/a/**`.
- An always-on rule with no scope (no globs, or `alwaysApply: true`) gets `applyTo: "**"`.
- A rule with `alwaysApply: false` and no scope or globs gets no `applyTo`. VS Code loads it when its `description` matches the task. `import copilot` preserves that rule's activation. [Custom instructions](https://code.visualstudio.com/docs/copilot/customization/custom-instructions)
- `description` and every `x-copilot` key go next to `applyTo`.

### Agents

[custom agent profiles](https://docs.github.com/en/copilot/reference/custom-agents-configuration) at `.github/agents/<name>.agent.md`. An existing `<name>.md` keeps its path. VS Code reads any `.md` there, so a second file would load twice.

- Frontmatter has `name`, `description`, and `tools` and `model` when set. An empty `tools: []` is written as is, because Copilot reads it as no tools while a missing key enables all of them.
- `x-copilot.name` sets a display name that differs from the file name. Import fills it when the two differ.
- Import moves native keys with no portable field (`user-invocable`, `disable-model-invocation`, `hooks`, ...) under `x-copilot`.
- Other `x-copilot` keys (`target`, `user-invocable`, `mcp-servers`, `reasoningEffort`, ...) are copied as written.
- A portable `hooks` field is not written. Set `x-copilot.hooks` for hooks that Copilot CLI runs only while that agent is selected ([agent-scoped hooks](https://docs.github.com/en/copilot/reference/hooks-reference#agent-scoped-hooks)).
- Portable agent `effort` gets a project sync note. Copilot CLI documents the native profile field [`reasoningEffort`](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference#custom-agent-frontmatter-fields); set it with `x-copilot.reasoningEffort`. This CLI field does not establish VS Code or cloud-agent support. `sync --scope user` keeps writing supported portable agent effort to `subagents.agents.<name>.effortLevel` in `~/.copilot/settings.json` (see [user-level output](@/docs/global-configuration-reference.md#global-output)).

### Skills

[Copilot skills](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/add-skills) at `.github/skills/<name>/SKILL.md`. Copilot also reads `.claude/skills/` and `.agents/skills/`. A skill found there and not in `.github/skills/` is written in place. `outputs.copilot.skills-dir` sends every skill to one directory.

`SKILL.md` keeps `argument-hint` and `disable-model-invocation`, unless another target writes the same skills folder ([agent skills](https://code.visualstudio.com/docs/copilot/customization/agent-skills)).

In a dedicated skills folder, sync maps unscoped `Read`, `Grep`, and `Bash` to `view`, `grep`, and `bash` in `allowed-tools`. Copilot can use those tools without asking for confirmation while the skill is active. Sync names any skipped tools or scoped patterns. To supply Copilot's own pre-approvals, set `x-copilot.allowed-tools` in a dedicated folder. Use `null` to omit the field for Copilot. [Skill frontmatter](https://github.com/microsoft/vscode/blob/69e2c7b7ab4fda0f3dae85a458e549901b2fbf38/src/vs/sessions/copilot-customizations-spec.md#L117-L125) · [GitHub's pre-approval guide](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/add-skills#enabling-a-skill-to-run-a-script)

Copilot has no commands, so each command becomes a skill there that only the user starts from the `/` menu ([commands](@/docs/spec-format/commands.md#tools-without-commands)).

### Old copies

Sync removes old `agent-<name>.instructions.md` and `skill-<name>.instructions.md` files.

### Chat modes

With `outputs.copilot.chatmodes-dir` set, each agent is also written as a VS Code [Custom Chat Mode](https://code.visualstudio.com/docs/copilot/customization/custom-chat-modes) at `<dir>/<name>.chatmode.md` with `description`, `model`, and `tools` frontmatter.

### Settings

`.github/copilot/settings.json` keeps its other keys and gets:

- the last portable `model`, as the Copilot CLI repository default.
- a portable `effort` of `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max`, as `effortLevel`; each model accepts a subset. Other values get a sync note.
- a settings spec's `x-copilot` block, for keys agnostic-ai has no field for, such as `respectGitignore`.
- `x-copilot.enabledPlugins` and `x-copilot.extraKnownMarketplaces`, the repository's default plugins and plugin marketplaces. Copilot CLI and Copilot in the cloud both read them. Repository values override personal ones for `enabledPlugins`; a marketplace's `autoUpdate` has no effect at this level ([CLI config reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference)).
- `x-copilot.deniedUrls`, Copilot's blocked URL list. No portable rule sets it. `allowedUrls` works only in your personal settings.
- every MCP spec with `disabled: true`, sorted, in `disabledMcpServers`. It is the only file setting that stops a configured server from starting ([CLI config reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference)).
- `import copilot` restores the model to `settings/copilot.yaml` and `effortLevel` as `effort` (or `x-copilot.effortLevel` when another settings spec sets a different effort), and keeps `enabledPlugins` and `extraKnownMarketplaces` unchanged under `x-copilot`. For `disabledMcpServers`, see [MCP](#mcp). Other Copilot-only keys stay in the native file.

### MCP

VS Code and Copilot CLI read different files, so sync writes both. Override them with `outputs.copilot.mcp-file` and `outputs.copilot.cli-mcp-file`.

- `.vscode/mcp.json` uses the VS Code schema: top-level `servers`, each with a `type` (`stdio`, `http`, or `sse`). The Copilot harness does not read the file; VS Code forwards eligible servers to it. A server that uses `${input:...}` or `${command:...}` is not forwarded, and `envFile`, `dev` and sandbox fields do not transfer ([VS Code MCP configuration](https://code.visualstudio.com/docs/agents/reference/mcp-configuration)). Sync owns `servers` and keeps other top-level keys, such as `inputs` and `sandbox`. It strips JSONC comments and reformats the file. Invalid JSONC stops the write.
- `.github/mcp.json` carries the same servers under `mcpServers`, since Copilot CLI rejects the `servers` key ([Copilot CLI MCP docs](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers)). Sync owns the whole file, and the whole root copy.
- Native files (`.github/mcp.json`, the opted-in root copy, and user `mcp-config.json`) keep `tools`, integer `timeout` in milliseconds, `oidc`, `deferTools` (`auto` or `never`), `filterMapping` (`none`, `markdown`, or `hidden_characters`), and an integer `slowConnectionThresholdMs` from 1 to 2147483647. Stdio servers also keep `cwd` and `disableToolCache`. HTTP/SSE servers keep `oauthClientId`, `oauthScopes`, `oauthPublicClient`, and `oauthGrantType` (`authorization_code` or `client_credentials`).

  Sync skips values of the wrong type. If any element of `oauthScopes` is not a string, it skips the whole field. Sync reports unsupported text values for `deferTools`, `filterMapping`, and `oauthGrantType`. Set these fields at the top level or under `x-copilot`, which wins. Sync leaves them out of the editor file. [CLI command reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference)
- `${NAME}` in `env`, `headers`, and `args` is written as `${NAME}` in the Copilot CLI files (`.github/mcp.json`, the opted-in root copy, and user `mcp-config.json`) and as `${env:NAME}` in `.vscode/mcp.json`. `${NAME:-default}` is written in the CLI files, and leaves the key out of the editor file with a sync note, since VS Code documents no default for `${env:NAME}`. A `url` reference becomes `${env:NAME}` in the VS Code editor file. Copilot CLI files omit that server. A URL reference with a default also omits that server from the editor file. The escape `$${NAME}` is written as the literal `${NAME}` in every file, `.vscode/mcp.json` included. `import copilot` reads both forms back as `${NAME}`, and a literal `${NAME}` in `.vscode/mcp.json` back as `$${NAME}`.
- Import reads wrapped or bare server maps from `.github/mcp.json` and the root `.mcp.json`. The root file wins a Copilot CLI tie. A same-name server in `.vscode/mcp.json` takes precedence for import. A project server listed in `disabledMcpServers` imports with `disabled: true`. Import keeps names without a matching project server under `x-copilot.disabledMcpServers` in `settings/copilot.yaml`. If another settings spec already sets that list, import names the missing entries and the spec to edit. Sync keeps names you added by hand when the specs change.
- A per-server `tools` list of allowed tools defaults to `*`. The editor file has no such key, and Codex's `tools` means something else.
- A `roots` list is copied as written. Neither VS Code nor GitHub documents it per server.
- `.vscode/mcp.json` keeps the legacy editor fields ([VS Code MCP configuration](https://code.visualstudio.com/docs/agents/reference/mcp-configuration)). Set them at the spec's top level or under `x-copilot`; `x-copilot` wins:
  - stdio servers: `cwd`, `envFile` (for example `${workspaceFolder}/.env`), and `sandboxEnabled` (macOS and Linux only).
  - stdio servers: `sandbox` with `filesystem.allowWrite`, `filesystem.denyRead`, `filesystem.denyWrite`, `network.allowedDomains`, and `network.deniedDomains`, each a list. VS Code reads allow rules only here, not in the top-level `sandbox`. Other keys are dropped.
  - remote servers: `oauth: {clientId, enterpriseManaged}`.
  - all servers: `dev.watch`, a glob or list of globs that restarts the server on change.
  - stdio servers: `dev.debug` (`debug: {type: "node"|"debugpy", debugpyPath}`). On a remote server it gets a sync note, and its watch patterns are still written.
- `.vscode/mcp.json` belongs to the Local harness, which VS Code removes in February 2027 ([GitHub changelog](https://github.blog/changelog/2026-11-16-vs-code-retires-the-local-harness-in-february-2027)). VS Code names a workspace-root `.mcp.json` as the native place for new setups. **MCP: Add Server** offers to save workspace servers to a root `.mcp.json` under the `mcpServers` key, only when `chat.mcp.workspaceRootConfig.enabled` is on (experimental) ([VS Code MCP servers](https://code.visualstudio.com/docs/agent-customization/mcp-servers), [VS Code MCP configuration](https://code.visualstudio.com/docs/agents/reference/mcp-configuration), [1.140 release notes](https://code.visualstudio.com/updates/v1_140)). A project without the `claude` tool can opt in:

    ```yaml
    outputs:
      copilot:
        root-mcp-file: .mcp.json
    ```

    Sync then also writes the servers there with the native fields above. Nested `oauth` and the other legacy editor fields stay in `.vscode/mcp.json`.

<details>
<summary>Why root .mcp.json is opt-in</summary>

VS Code always reads a root `.mcp.json`. In a trusted workspace it starts those servers, along with the ones from `.vscode/mcp.json`, with no prompt. VS Code does not say which file wins when both define the same server name.

The `claude` target writes `.mcp.json` too. A plain server is identical from both, so sync writes it once. A field only one tool documents, such as Claude Code's `timeout` or Copilot CLI's `tools`, makes the copies differ, and sync stops with an conflicting output files. VS Code does not say which copy wins ([design notes on #1533](https://github.com/Chemaclass/agnostic-ai/issues/1533#issuecomment-5919420911)).

</details>

### Hooks

`sync --scope user` writes user hooks to `~/.copilot/hooks/agnostic-ai.json`, or `$COPILOT_HOME/hooks/agnostic-ai.json` when set. Copilot CLI combines all user `*.json` hook files with repository hooks. This native user route was checked against the [hooks reference](https://docs.github.com/en/copilot/reference/hooks-reference) on October 11, 2026.

`import --scope user copilot` reads those user files. It keeps matching handwritten handlers in their original file, so sync adds no duplicate. Unsupported entries stay native with a skip reason. If an imported neighboring handler changes, sync stops and names its file. Make the native entry match the spec, or move the original file outside the hooks directory before syncing. On a fresh machine, sync creates the imported handlers in the managed file.

Hooks go to `.github/hooks/agnostic-ai.json` unless `outputs.copilot.hooks-file` overrides the path. Copilot CLI and cloud agent merge every `.github/hooks/*.json` file. Cloud agent uses the hooks file only once it is on the repository's default branch ([cloud agent hooks](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/use-hooks)). Copilot documents 14 events. [Hooks reference](https://docs.github.com/en/copilot/reference/hooks-reference)

With `builtins: [memory]`, a `SessionStart` hook adds the [shared memory](@/docs/memory.md) index to the session. Copilot CLI reads the index from `additionalContext`. VS Code reads it from `hookSpecificOutput.additionalContext` with `hookEventName: "SessionStart"`.

For a hook with one plain shell command, Copilot uses the same `command` in both shells. Set `commandWindows` to write `bash` from `command` and `powershell` from `commandWindows`.

- The wrapper is `{"version": 1, "hooks": {...}}` with an **integer** version. Each entry is flat, `{"type": "command", "matcher": ..., "command": ..., "timeoutSec": ...}`, not Claude Code's nested `{matcher, hooks: [...]}` group.
- `event:` is copied as written. Copilot accepts PascalCase (`PreToolUse`, the "VS Code compatible" format) and camelCase (`preToolUse`).
  - PascalCase matches the way Claude Code does and uses its tool names, so `matcher: Bash` works unchanged.
  - camelCase matches the whole value against the matcher as a regex. The value depends on the event: Copilot's lowercase tool names (`bash`, `edit`, `view`, ...) on `preToolUse`, `postToolUse`, and `permissionRequest`, the subagent's name on `subagentStart`, `notification_type` on `notification`, and `manual` or `auto` on `preCompact` ([matcher filtering](https://docs.github.com/en/copilot/reference/hooks-reference#matcher-filtering)).
  - Copilot skips a hook with an invalid regex matcher. `sync` reports that, a Claude tool name on a camelCase event, and a matcher on an event that documents none.
  - `userPromptTransformed` and `subagentStart` exist only in camelCase. A PascalCase `SubagentStart` (valid in Claude Code and Codex) never fires, and `validate` flags it.
- Command hooks also take `cwd` (relative to the repository root, or absolute) and `env` (with variable expansion), set at the spec's top level or under `x-copilot`. Both are Copilot-only and survive import.
  - With a relative `cwd`, sync writes the script path relative to that directory. So `.agnostic-ai/hooks/guard.sh` with `cwd: sub` becomes `../.agnostic-ai/hooks/guard.sh`, and import restores the repository-relative path.
  - The path is the first word of `command`, or the second after an interpreter such as `bash`, or it is in `exec` and `args`.
  - Absolute paths, `$`-prefixed paths, and commands that are not paths stay as written. So does every path when `cwd` is absolute or outside the repository.
- `import copilot` reads back command handlers, HTTP handlers (`url`, `headers`, `allowedEnvVars`), and `sessionStart` prompt handlers.
- A spec with `args` is written in Copilot's form without a shell, `{"type": "command", "exec": <command>, "args": [...]}`, for paths or arguments with spaces. Copilot does not allow `exec` next to `command`, so the program moves out of `command`. Claude Code's form keeps it there. Only Copilot CLI runs this form. Cloud agent runs only `bash` or `command` entries, so `sync` adds a sync note. Leave `args` unset for a hook that must run under cloud agent.

- A [portable](@/docs/spec-format/hook-reference.md#portable-events) `before-tool` hook lands on `PreToolUse` and runs through `.github/hooks/scripts/agnostic-ai-portable-hook.sh`. Exit 2 denies the call and uses stderr as `permissionDecisionReason`. Exit 1 also denies, so a broken guard keeps blocking. Claude Code reports an error and goes on instead. A hook with [`decision: stdout`](@/docs/spec-format/hook-reference.md#decision-on-stdout) runs through the same wrapper. Import reads it back as the portable spec.

**Every hook runs twice when you sync `claude` and `copilot` together.** Copilot also reads `.claude/settings.json` and `.claude/settings.local.json` and runs every entry for an event. Both are default targets, so a formatter runs twice, an audit hook writes twice, and a blocking `preToolUse` returns two decisions. Unlike Cursor and Trae, Copilot has no switch to stop this. Give the hook spec a single `target:`.

**Copilot reads Claude settings too.** Copilot CLI reads `companyAnnouncements`, `disableAllHooks`, `enabledPlugins`, `extraKnownMarketplaces`, and `hooks` from `.claude/settings.json` and `.claude/settings.local.json` ([CLI config reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference)). agnostic-ai writes `hooks`, and `enabledPlugins` via `outputs.claude.settings.enabledPlugins`, so that key also sets the Copilot CLI plugin policy for the repository. Set it on purpose, or drop `claude` if the two tools need different plugins. GitHub documents only the `.github/copilot/settings.json` keys as read by Copilot in the cloud, so for plugins both should load, use `x-copilot.enabledPlugins` (see [Settings](#settings)).


### Cloud setup steps {#cloud-setup-steps}

Set `x-copilot.setup-steps: true` on an environment spec to turn `install` into the [Copilot setup workflow](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/customize-the-agent-environment). For example:

```yaml
install: npm ci
x-copilot:
  setup-steps:
    runs-on: ubuntu-latest
    timeout-minutes: 30
```

Sync uses the last `install` and the last `x-copilot.setup-steps` from shared environment specs. Personal files under `.agnostic-ai/local/` do not contribute to the committed workflow. It writes one `copilot-setup-steps` job with a pinned checkout, then any extra `steps` you set, then `install`. The default job uses `ubuntu-latest` and `permissions: { contents: read }`. The map accepts `runs-on`, `permissions`, `services`, `snapshot`, `timeout-minutes` from 1 to 59, `steps`, and a `checkout` override with the full 40-character commit hash of `actions/checkout`. If you set `permissions`, include `contents: read` so checkout can read private repositories.

Sync writes each pinned action as `uses: <action>@<sha> # <version>`, the form that Renovate, Dependabot and pin policies read. The default checkout gets its release tag, such as `# v7`. YAML drops a bare `# v7` from your spec, so quote the value to keep the version on a step's `uses` or on `checkout`:

```yaml
install: go mod download
x-copilot:
  setup-steps:
    checkout: "3d3c42e5aac5ba805825da76410c181273ba90b1 # v7"
    steps:
      - uses: "actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7"
        with:
          go-version-file: go.mod
```

Sync writes that step as `- uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7`. A value without a comment is written as it is. Only a `#` after a space starts the comment, so `docker://alpine#tag` keeps its `#`. Lint rejects a comment with a line break or other control character.

Commit `.github/workflows/copilot-setup-steps.yml` on the default branch. Sync leaves this path out of its managed ignore block. Copilot runs these steps in sessions on Actions. You can also run the workflow manually from the Actions tab. Sync and `doctor --fix` keep an existing hand-written workflow and report a conflict if its contents differ. `import copilot` leaves the workflow in place.

## Config keys

| Key | Default | Notes |
|---|---|---|
| `outputs.copilot.instructions-dir` | `.github/instructions` | |
| `outputs.copilot.agents-dir` | `.github/agents` | |
| `outputs.copilot.skills-dir` | `.github/skills` | |
| `outputs.copilot.mcp-file` | `.vscode/mcp.json` | |
| `outputs.copilot.cli-mcp-file` | `.github/mcp.json` | Copilot CLI's own file, `mcpServers` key |
| `outputs.copilot.root-mcp-file` | unset, opt-in | writes the same servers to `.mcp.json` in the workspace root, under the `mcpServers` key |
| `outputs.copilot.chatmodes-dir` | empty, opt-in | writes one Custom Chat Mode per agent |
| `outputs.copilot.rules-file` | unset | writes all always-on rules into that one file and skips the instructions that point to source specs |
| `outputs.copilot.hooks-file` | `.github/hooks/agnostic-ai.json` | |
| `outputs.copilot.setup-file` | `.github/workflows/copilot-setup-steps.yml` | Writes the workflow elsewhere. Copilot cloud agent reads only `.github/workflows/copilot-setup-steps.yml`. Copilot code review also reads `.github/workflows/copilot-code-review.yml` in its place when that file exists ([code review docs](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/use-code-review)). GitHub documents no job name for that file, so do not set this key to it. |

## Import

`agnostic-ai import copilot` reads:

| Source | Becomes |
|---|---|
| `.github/copilot-instructions.md` | `.agnostic-ai/AGNOSTIC_AI.md`, whole. Only a rules block that `sync` wrote also becomes `<rules>/<name>.md` specs |
| `.github/instructions/<name>.instructions.md` | `<rules>/<name>.md`. Files with an `agent-` or `skill-` prefix become agents and skills |
| `.github/agents/<name>.agent.md` and `.github/chatmodes/<name>.chatmode.md` | `<agents>/<name>.md`, keeping the frontmatter keys Copilot output does not use |
| `.github/skills/<name>/`, `.agents/skills/<name>/`, `.claude/skills/<name>/` | `<skills>/<name>/`. Native pre-approvals go under `x-copilot.allowed-tools`. Other tools that write that folder keep the same native values in their own override |
| `.github/prompts/<name>.prompt.md` | `<commands>/<name>.md`, unless that spec exists. `description`, `argument-hint` and `model` stay; other keys, such as `mode` and `tools`, move under `x-copilot`. Sync never writes prompt files, so the file stays and Copilot lists it next to the skill sync writes from it: delete it after import. Import names each such file, and `doctor` lists it while the skill exists |
| `.github/hooks/*.json` | one target-scoped hook spec per handler |
| `.vscode/mcp.json`, `.github/mcp.json`, `.mcp.json` | `<mcps>/<name>.yaml` |
| `.github/copilot/settings.json` `disabledMcpServers` | [Project server flags and names from outside the project](#mcp) |
| `.github/copilot/settings.json` `model`, `effortLevel`, `enabledPlugins`, `extraKnownMarketplaces` | `<settings>/copilot.yaml`: `model`, `effort` as in [Settings](#settings), and the plugin keys under `x-copilot`, unless another settings spec for Copilot sets them |

If you set `outputs.copilot.skills-dir`, import checks that directory first. All three default skill directories are [documented](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/add-skills). On a name clash, `.github/skills` wins, then `.agents/skills`, then `.claude/skills`, matching the [Copilot CLI skill search order](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference#skill-locations).

User-level import reads these native server fields from `mcp-config.json`. Sync adopts equal imported servers and keeps unrelated user content.
