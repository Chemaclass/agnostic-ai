+++
title = "Antigravity native reference"
description = "Native field mappings, config keys, and import coverage for antigravity."
weight = 141

[extra]
nav_title = "Antigravity reference"
group = "Reference"
+++

# Antigravity native reference

Start with the [Antigravity setup](@/docs/targets/antigravity.md).

## Native mappings


### Entry point

`.agents/AGENTS.md` is the [documented per-directory entry point](https://antigravity.google/docs/rules) (`<dir>/.agents/AGENTS.md` or `<dir>/.agents/GEMINI.md`, both `always_on` and frontmatter-free). It stays apart from the root `AGENTS.md` that Codex, Amp, and Warp use.

### Paths

Rules, skills, and MCP go to the plural `.agents/` form Antigravity prefers ([rules](https://antigravity.google/docs/rules), [skills](https://antigravity.google/docs/skills?tab=ide)). Antigravity lists the singular paths as legacy.

### Plugins

Point any output folder or file key at `.agents/plugins/<name>/` to ship those specs as a [workspace plugin](https://antigravity.google/docs/plugins), active only in that project. agnostic-ai writes the required `plugin.json` at the plugin root, one per plugin, when an output key points at a component of the [plugin layout](https://antigravity.google/docs/build-plugins#supported-components): `skills/`, `agents/`, `rules/`, `hooks.json`, `mcp_config.json`, or `mcp.json`. A path inside a component, such as `.agents/plugins/team/skills/extra`, gets no manifest.

To bundle MCP servers in a plugin, set `outputs.antigravity.mcp-file` to `.agents/plugins/<name>/mcp_config.json`, the path in the [plugin documentation](https://antigravity.google/docs/build-plugins). Sync also recognizes `mcp.json` for the manifest and notes the documented filename. The standalone file stays at `.agents/mcp_config.json`.

If the plugin already has `.antigravity-plugin/plugin.json`, sync keeps it as the preferred manifest. Sync removes any root duplicate it can prove it wrote. A root manifest written by hand stays.

### Rules

Every file starts with frontmatter declaring a `trigger`. Antigravity [silently discards](https://antigravity.google/docs/rules) a file without one or with an unknown value. The generated-file header follows the closing `---`.

- `alwaysApply` is checked first, as in [Devin Desktop / windsurf](@/docs/targets/windsurf.md) and Cursor. `true` writes `trigger: always_on` and ignores `globs`, so the rule that `new rule` creates (`globs: "**/*"` plus `alwaysApply: true`) stays always-on. When unset, it counts as `false` if `globs` holds something other than a catch-all such as `**/*`, and as `true` otherwise.
- With `alwaysApply: false` (or `globs` and no `alwaysApply`), `globs` becomes `trigger: glob` plus a quoted, comma-joined `globs`. A `description` alone becomes `trigger: model_decision`. A rule with neither becomes `trigger: manual` (loads only on an @-mention). The Antigravity CLI [does not support rule mentions](https://antigravity.google/docs/rules), so a `manual` rule does not load there. Each case has the field it needs, so no sync note appears. `description` is kept on any trigger.
- **`x-antigravity.trigger` overrides the mapping.** `import antigravity` writes it, because the portable fields cannot always recover the trigger. A `manual` rule with a `description` would come back as `model_decision`. An override missing its field (`globs` for `glob`, `description` for `model_decision`), or outside `always_on`/`glob`/`model_decision`/`manual`, becomes `trigger: manual` with a sync note, never `always_on`.
- **24,000-byte cap.** Antigravity [truncates](https://antigravity.google/docs/rules) a rule file over 24,000 bytes after expanding `@[label](path)` includes. agnostic-ai writes it in full and adds a sync note, so split the rule. The count covers the written file (frontmatter, generated-file header, heading) and expands the built-in memory rule's project and checkout personal indexes, stripping included frontmatter. Other rules' includes are not counted.
- **20,000-token budget.** All `always_on` rules share 20,000 tokens. Past it, Antigravity replaces its largest rules with a `path: description` pointer. `sync` gives no note, so give large rules a `description`.
- **Scoped rules**: `scope: <dir>` writes to `<dir>/.agents/rules/<name>.md` with the same frontmatter. Antigravity [documents](https://antigravity.google/docs/rules) that it does not load rules from folders below the workspace. Use a workspace rooted at the scoped directory when relying on those rules.

### Agents

One custom subagent at `.agents/agents/<name>/agent.md`, the nested form in [Antigravity's subagent reference](https://antigravity.google/docs/subagents) (a flat form also exists). Frontmatter has the required `name` and `description`. The body is the system prompt.

- Goose and OpenHands scan only top-level `.md` files in that folder. The nested form keeps Antigravity's `model` tier apart from their model IDs. `import antigravity` reads flat files only when no nested profile exists, so it skips their agents.
- **Devin reads this folder too.** With `windsurf` in `targets`, Devin finds this profile and `.devin/agents/<name>.md` under one name, and only the Devin copy has `allowed-tools`. See the [shared agent discovery](@/docs/target-behavior.md#spec-kind-behavior).
- A portable `tools` list is dropped with a sync note. Antigravity has its own names (`read_file`, `write_file`, `edit_file`, `run_command`, ...), and an unknown one can hang the subagent. Set `x-antigravity.tools` instead.
- `model` is a tier (`inherit`, `flash_lite`, `flash`, `pro`), so any other value is dropped the same way. The [plugin reference](https://antigravity.google/docs/build-plugins) documents `flash_lite`, accepted by the released plugin parser. Set it through `model` or `x-antigravity.model`.
- Other documented keys (`mainAgent`, `subagent`, `commandExecutionPolicy`, `mcpServers`, `excludeDefaultComponents`, and the path lists `skills`, `plugins`, `rules`, `agents`, `hooks`) go under `x-antigravity`.
- In those path lists, a relative path resolves from the folder that holds `agent.md` (`.agents/agents/<name>/`), a path starting with `//` resolves from the repository root, and a path starting with `/` is absolute.

### Skills

Antigravity's [native skills layout](https://codelabs.developers.google.com/getting-started-with-antigravity-skills), shared with every tool that writes `.agents/skills/` (see [shared skills](@/docs/target-behavior.md)), so identical folders are written once. Frontmatter is cut to `name` and `description`. Files next to the skill are copied unchanged. `sync --scope user` writes `~/.gemini/config/skills/<name>/`, the [user-level path](https://antigravity.google/docs/skills?tab=ide) for the IDE and Antigravity app.

Antigravity documents no field that keeps a skill user-only: the agent reads relevant skills on its own, and `/<skill-name>` runs one by hand ([Antigravity skills](https://antigravity.google/docs/skills)). Its `disable-slash-command: true` does the opposite, leaving the skill to the model. So `disable-model-invocation` is dropped with a note, and commands are skipped.

### MCP

One `mcpServers` object in `.agents/mcp_config.json` ([docs](https://antigravity.google/docs/mcp?tab=ide)).

- Antigravity connects to remote servers over Streamable HTTP only. Sync leaves out `sse` and `ws` servers with a note. Set `type: http` when the address also serves Streamable HTTP, or `x-antigravity.type: http` to keep `sse` for other tools.
- agnostic-ai writes remote servers with `serverUrl`. Antigravity also accepts `url` as an alias; `httpUrl` is unsupported. stdio servers have `command`, `args`, `env`, and `cwd`. Remote ones add `headers`.
- Both kinds accept `disabled` by that name (see [`disabled` support by target](@/docs/spec-format/mcps-reference.md#disabled-support-by-target)), unlike Codex and Kilo, which write `enabled: false`.
- A portable `timeout` (milliseconds) becomes `timeoutSeconds`, rounded up to whole seconds. Antigravity uses that one value to connect, list tools, and run each tool call, so a small value also shortens the connect limit. `x-antigravity.timeoutSeconds` is written as given and wins. `x-antigravity.timeout` is read as whole seconds and written as `timeoutSeconds` too; Antigravity never gets a `timeout` key. Set `x-antigravity.timeoutSeconds` to `-1` to turn both limits off.
- `authProviderType`, `oauth`, `disabledTools`, `description`, `roots`, and any new field go under `x-antigravity`, like Zed and Warp.

### Hooks

Hooks are merged into `.agents/hooks.json` (or `outputs.antigravity.hooks-file`), the [documented location](https://antigravity.google/docs/hooks?tab=ide).

- **Keyed by definition name, not event**, unlike every other tool with hooks. Each spec becomes a top-level definition named after it, holding its one event. `disabled: true` writes `enabled: false` beside the event key, the reverse of MCP's literal `disabled`.
- `PreToolUse` and `PostToolUse` accept `{matcher, hooks: [...]}` groups. `SessionStart`, `PreInvocation`, `PostInvocation`, and `Stop` take a plain list of handlers. Sync reports and ignores matchers on those four events. Sync also reports and skips unsupported events. `SessionStart` runs once per conversation, before the first model call. Use `event: SessionStart` or `x-antigravity: {event: SessionStart}` because sync has no mapping for `on: session-start`.
- Per handler: `type` (defaults to `"command"`, and is always written), `command`, and optional `timeout` (seconds, vendor default 30).
- A Claude-style matcher is valid regex that matches none of Antigravity's tool names. It is written as is with a sync note, as in OpenHands, Crush, and Windsurf. Matchers compare the active tool name verbatim (`read_file`, `write_file`, `edit_file`, `run_command`, ...). The retired names `view_file`, `write_to_file`, and `replace_file_content` are not rewritten and match nothing, so a matcher that lists one gets the same note. Sync leaves the matcher as written.

`hook run` reads a successful Stop reply of `{}` as `allow`, matching the [plugin guide](https://antigravity.google/docs/build-plugins) and the `agy` 1.5.8 backend. A string `decision: "continue"` still reads as `block`. A `PreToolUse` reply without `decision` defaults to `allow`.

Antigravity fails open for user and workspace hooks: a missing or non-executable binary, a non-zero exit, a timeout, invalid JSON, or an unrecognized `PreToolUse` decision is logged and ignored, and the agent continues as if the hook produced no output. `hook run` reads each of these as `allow`, with a note, on every event. A safety gate must exit 0 and print `{"decision": "deny"}`. Organization-required `PreToolUse` hooks set by enterprise administrators stay fail-closed, and `hook run` cannot tell them apart.

### Commands

The public-preview docs do not confirm them, so they are skipped with a warning. `on-unsupported: silent` suppresses it.

<details>
<summary>Leftovers from older versions</summary>

- Older versions wrote the undocumented `.agent/AGENTS.md`. Sync renames a file it wrote there to `.agent/AGENTS.md.bak`.
- Sync removes the `.agent/rules` and `.agent/skills` files it wrote, unless `outputs.antigravity.rules-dir` / `skills-dir` opts back into the legacy path.
- Agents used to be flattened into `.agents/rules/agent-<name>.md`, which the subagent loader does not read. Sync removes the copy it wrote for every current agent.
- Sync removes a flat agent profile it wrote when no enabled tool still writes it. With Goose or OpenHands enabled, it stays as their output.
- The IDE still loads `~/.gemini/antigravity/skills/`, which older versions wrote, but the Antigravity app does not. Move those skills or re-run `sync --scope user`.

</details>


## Config keys

| Key | Default | Notes |
| --- | --- | --- |
| `outputs.antigravity.rules-dir` | `.agents/rules` | |
| `outputs.antigravity.agents-dir` | `.agents/agents` | |
| `outputs.antigravity.skills-dir` | `.agents/skills` | |
| `outputs.antigravity.mcp-file` | `.agents/mcp_config.json` | |
| `outputs.antigravity.hooks-file` | `.agents/hooks.json` | |
| `outputs.antigravity.rules-file` | unset | writes one legacy merged file and skips the instructions that point to source specs |

## User configuration {#global-configuration}

`agnostic-ai sync --scope user --only antigravity` adds your home MCP specs to `~/.gemini/config/mcp_config.json`, using the same fields as project output. A disabled server keeps `disabled: true`.

For the Antigravity IDE, home sync writes named hooks to `~/.gemini/config/hooks.json` only when the hook spec explicitly selects `antigravity`. Other hook entries in the shared file stay.

`agnostic-ai import --scope user antigravity` reads this file, maps `serverUrl` back to `url`, and keeps extra fields under `x-antigravity`. The same command imports representable named home hooks. See [user-level MCP ownership and name conflicts](@/docs/global-configuration-reference.md#global-mcp-servers).

## Import

`agnostic-ai import antigravity` reads `.agents/rules`, `.agents/skills/` (with bundled files), and `.agents/AGENTS.md`. It falls back to `.agent/rules`, `.agent/skills/`, and `.agent/AGENTS.md` only when the preferred path is absent. It also looks for `<dir>/.agents/rules/` copies to rebuild scoped rules.

- **Triggers**: `trigger` becomes `alwaysApply` (`always_on` to `true`, `glob`/`model_decision`/`manual` to `false`). It is also kept under `x-antigravity.trigger`, which `sync` reads first, so a `manual` rule with a `description` stays `manual`. An unknown `trigger` gets no `alwaysApply` and a warning, and `sync` writes it as `manual`, never `always_on`.
- **Globs**: `globs` is kept, and the singular `glob:` is merged into it.
- **Agents and MCP**. Nested profiles win over flat files. Import renames `serverUrl` to `url` and keeps other fields under `x-antigravity`. It also moves the agent's `tools`, `commandExecutionPolicy`, `mainAgent`, `subagent`, `mcpServers`, `skills`, `plugins`, `excludeDefaultComponents`, `rules`, `agents`, and `hooks` there. Sync writes those fields back. Remove a field from the agent file and the next import drops it from the spec.

  Import warns and omits an inline `mcpServers` entry when it may contain a credential or cannot be read safely. Examples include a URL password, `api_key` query, header, `env` value, argument, unknown key, or `oauth` secret. Antigravity has no `${NAME}` form for these entries. An older import may have left top-level `excludeDefaultComponents`, `rules`, `agents` or `hooks` on an agent spec. Import leaves them in place, because another target may read them. Antigravity ignores a top-level copy and writes the values from `x-antigravity`. Delete a top-level copy that no other target needs. If an older sync already removed a key from the agent file, move its value under `x-antigravity` by hand. An older import may also have left a stale top-level `tools` list: delete it, or delete the spec and import again.
- **Plugin files**: import reads the configured `outputs.antigravity.mcp-file`, `agents-dir`, and `rules-dir`. These paths can point into `.agents/plugins/<name>/`. Import does not use `skills-dir`. Skills come from `.agents/skills/`, with `.agent/skills/` as a fallback. Import skips everything else under `.agents/plugins/`.

Absolute MCP file paths must resolve inside the project and outside `.git`. Import previews use the same boundary through project links and Windows short paths; a source folder alias does not grant access to an outside MCP file.
