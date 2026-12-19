+++
title = "OpenHands native reference"
description = "Native field mappings, output keys, and import coverage for openhands."
weight = 201

[extra]
nav_title = "OpenHands reference"
group = "Reference"
+++

# OpenHands native reference

Start with the [OpenHands setup](@/docs/targets/openhands.md).

## Native mappings


### Skills

- Written identically to the other `.agents/skills/` tools, so the shared folder is written once.
- The [OpenHands skills docs](https://docs.openhands.dev/overview/skills) document no field that keeps a skill user-only.
- The SDK reads `disable-model-invocation`, but such a skill then runs only when a `triggers` keyword appears in a message, not by name.
- Sync does not write it: `disable-model-invocation` is dropped with a note, and commands are skipped.

### Agents

OpenHands loads `.agents/agents/<name>.md` and `.openhands/agents/<name>.md` in local conversations. The first directory wins when the declared agent names match. When sync writes a primary agent, it names any file in `.openhands/agents/` that OpenHands will ignore. Edit the portable spec to change that agent. The files share Goose's format: `name`, `description`, an optional free-form `model`, and the prompt body.

- Each server in an agent's `mcpServers` is written in full under `mcp_servers`, the only form OpenHands takes. `x-openhands.mcp_servers` replaces the list.
- Goose has no such key. While Goose writes the same folder, sync writes no servers and prints a note. Set `outputs.openhands.agents-dir` to `.openhands/agents`.
- A generic `tools` list is dropped with a sync note, because OpenHands uses its own tool names (`file_editor`, `terminal`). Set `x-openhands.tools` with those names.
- For an OpenHands profile that differs from Goose's, point `outputs.openhands.agents-dir` at `.openhands/agents`.
- A portable `color` is dropped with a sync note, because [Goose's agent frontmatter](https://github.com/aaif-goose/goose/blob/main/documentation/docs/guides/context-engineering/custom-agents.md) has no color. Set `x-openhands.color` to a [Rich color name](https://rich.readthedocs.io/en/stable/appendix/colors.html) to write it.

### Rules

An always-on rule goes into the `## Rules` block of `AGENTS.md`, and so does a rule with a catch-all `globs` or `paths`. A rule is always-on when it has no `globs`, no `paths`, and no scope from its folder or frontmatter. A rule with file patterns but no directory scope also appears there with an `Applies to` line.

### Path-triggered rules

A scoped rule becomes `.agents/skills/<name>.md` with a `paths:` list. Local OpenHands conversations load it when a touched file matches a pattern. ACP-backed conversations skip this injection because the ACP server runs the tools. The flat file keeps the rule out of Codex skill discovery. The `outputs.openhands.skills-dir` setting applies to both skills and rules. [OpenHands path-triggered rules](https://docs.openhands.dev/overview/skills/path)

A rule named `skill`, `readme`, or another name OpenHands reserves gets a `-path-rule` filename suffix. Sync adds a number when another rule already uses that filename. OpenHands sees each rule under a `path-rule/` name, so it can load a rule and a skill with the same spec name.

A full `agnostic-ai sync` removes old rule folders recorded as generated. For a hand-written rule in the old `<name>/SKILL.md` form, import it and check the flat output before removing the original.

### Hooks

OpenHands [reads `.openhands/hooks.json` (`outputs.openhands.hooks-file`) per repository in Agent Canvas, OpenHands Cloud, and OpenHands Enterprise](https://docs.openhands.dev/openhands/usage/customization/hooks).

- [`agnostic-ai hook run`](@/docs/cli-reference/hook-diagnostics.md#hook-run) tests command hooks before a session, with OpenHands's event data, shell, and timeout.
- Hooks load only from the working folder, so a root `.openhands/hooks.json` does not apply when OpenHands works in a subfolder.
- Six events: `PreToolUse`, `PostToolUse`, `UserPromptSubmit`, `Stop`, `SessionStart`, `SessionEnd`.
- Set `x-openhands.name` to name a command handler. For commands with different names, use `x-openhands.names` instead. List one name per command in order. Use `""` for an unnamed command.
- Sync writes the Claude form (PascalCase keys inside a `{"hooks": {...}}` wrapper). OpenHands also accepts its own unwrapped snake_case form.
- A command handler has `command`, `type: command`, and optional `timeout` (seconds, default 60) and `async`.
- OpenHands SDK 1.68 supports project `prompt` and `agent` handlers. Set `target: openhands` and put `type` and the native fields under `x-openhands`. `prompt` needs text in `prompt`. `agent` can set `system_prompt`, `tools`, and `max_iterations`. Both can set a native `name` and `timeout`. Leave `command` and `async` unset for either model handler. [OpenHands SDK hook fields](https://github.com/OpenHands/software-agent-sdk/blob/v1.68.0/openhands-sdk/openhands/sdk/hooks/config.py).
- `matcher` applies only to the two ToolUse events.
- A Claude matcher such as `Bash` matches nothing, because OpenHands calls that tool `terminal`. Sync adds a note and does not rename it. OpenHands documents only `terminal`, `*`, and regex.

#### Local SDK user hooks

`sync --scope user --only openhands` writes command hooks to `~/.openhands/hooks.json` or `hooks.json` in an absolute `OH_PERSISTENCE_DIR`. It keeps existing entries and their JSON layout. It skips hook events outside the six the SDK accepts (`PreToolUse`, `PostToolUse`, `UserPromptSubmit`, `Stop`, `SessionStart`, `SessionEnd`) and prints a note for each. The SDK's default loader reads a project hooks file first and falls back to the user file. The agent server can load both when enabled and puts project handlers first. [SDK loader](https://github.com/OpenHands/software-agent-sdk/blob/v1.68.0/openhands-sdk/openhands/sdk/hooks/config.py) · [Agent server loader](https://github.com/OpenHands/software-agent-sdk/blob/v1.68.0/openhands-agent-server/openhands/agent_server/hooks_service.py).

If `OH_PERSISTENCE_DIR` changes or is unset, sync refuses to edit hooks in a previous SDK directory outside your user directories. Restore the variable to the directory shown in the error, or use `agnostic-ai sync --scope user --except openhands` to sync other tools and leave the hooks in place.

Before switching from an SDK directory outside your home, remove its managed hook specs and sync with the old `OH_PERSISTENCE_DIR`. You can then change the directory and restore the specs.

### MCP

No file. OpenHands keeps MCP servers in its [settings store](https://docs.openhands.dev/openhands/usage/settings/mcp-settings). Add them in Agent Canvas under **Customize > MCP Servers**, or pass `mcp_config` to the SDK. It reads no project file and ignores the `[mcp]` section of a project `config.toml` (legacy V0).

- A project or home MCP spec gets one sync note that points at **Customize > MCP Servers**.
- An agent's `mcpServers` still reach its `mcp_servers` ([Agents](#agents)). A remote `api_key` becomes an `Authorization: Bearer <key>` header, [as OpenHands sends it](https://docs.openhands.dev/openhands/usage/settings/mcp-settings). An `Authorization` entry in `headers` wins.
- `timeout` gets a sync note: it is not mapped into an agent's `mcp_servers`. Agent Canvas offers an optional SHTTP timeout in seconds in its [server editor](https://docs.openhands.dev/openhands/usage/settings/mcp-settings#server-fields).

### Environments

`install` writes `.openhands/setup.sh`, the [repository setup script](https://docs.openhands.dev/openhands/usage/customization/repository). No OpenHands product runs it reliably on its own:

- Standalone Agent Canvas: manual. Open the conversation's terminal and run `bash .openhands/setup.sh` from the repository root.
- Standalone prompt automations: skipped.
- Enterprise 1.113.0 or later runs the script with Bash before the agent's first turn. On 1.112.0 and earlier, automatic setup can fail with `source: not found` because Enterprise calls `source` through `/bin/sh`; the conversation can still start, and an automation can report completion although the script never ran.

OpenHands names a `SessionStart` hook as its newer option for workspace preparation, on a backend that loads repository hooks. Sync does not write one for `install`. What sync does write:

- The file has a `#!/bin/bash` line, the generated-file header, then `install` as written.
- OpenHands runs `chmod +x` itself, so sync does not set the executable bit.
- `terminals` (Cursor's long-running dev processes) gets a sync note, because the setup script is one-shot, not a set of long-running processes.
- With several environment specs, the last `install` wins, as for Cursor.

<details>
<summary>Legacy config.toml and mcp.json</summary>

- The next sync removes a `config.toml` that an earlier release wrote.
- `import openhands` still reads the `[mcp]` table of a legacy `config.toml` into specs.
- Only the unmaintained OpenHands-CLI reads `~/.openhands/mcp.json`. `sync --scope user` no longer writes it.
- The next `sync --scope user` removes the servers sync recorded as its own there, including a hand-written server an earlier sync adopted because it matched a spec exactly. Other servers stay.
- Sync also removes the file when it created it and nothing else is left. Run `sync --scope user --backup` to keep a copy first.
- `import --scope user openhands` still reads the file into specs.

</details>



## Config keys

| Key | Default |
| --- | --- |
| `outputs.openhands.agents-dir` | `.agents/agents` |
| `outputs.openhands.skills-dir` | `.agents/skills` |
| `outputs.openhands.hooks-file` | `.openhands/hooks.json` |
| `outputs.openhands.setup-file` | `.openhands/setup.sh` |

`outputs.openhands.mcp-file` no longer has an effect.

## Import

`agnostic-ai import openhands` reads the OpenHands files back into specs:

| Source | Becomes |
|--------|---------|
| `AGENTS.md` embedded `## Rules` block (`### <name>` children) | `<rules>/<name>.md` per rule |
| `.agents/skills/<name>.md` or `.agents/skills/<name>/SKILL.md` with `paths` | `<rules>/<name>.md` with `paths` |
| `.agents/skills/<name>/SKILL.md` (+ bundled files) | `<skills>/<name>/SKILL.md`, with `triggers` under `x-openhands` |
| `.openhands/skills/` and `.openhands/microagents/` (legacy) | the same, read after `.agents/skills/` |
| flat `<name>.md` in any of those three directories | a rule, or a skill when it has `triggers` (kept under `x-openhands`) |
| `.agents/agents/<name>.md`, `.openhands/agents/<name>.md`, or the configured agent output directory inside the project | `<agents>/<name>.md`, with native `skills`, `tools`, `permission_mode`, `color`, `hooks`, `max_iteration_per_run`, `max_budget_per_run`, `condenser`, `profile_store_dir`, `mcp_config` and `mcp_servers` under `x-openhands` |
| `.openhands/hooks.json` | one spec per model handler or per run of consecutive commands with the same `timeout` and `async` in a matcher group |
| `config.toml` `[mcp]` table (legacy V0) | `<mcps>/<name>.yaml` per server |
| `.openhands/setup.sh` | `<environments>/openhands-setup.yaml` with the script as `install` |
| `AGENTS.md` | `.agnostic-ai/AGNOSTIC_AI.md` |

- `.agents/skills/` wins a name clash with the legacy folders, as in OpenHands.
- Agent import keeps the primary native directory first, then the secondary directory, then any additional configured output directory.
- Hooks import from both layouts. Snake_case `pre_tool_use` comes back as `PreToolUse`.
- Fresh hook imports keep native handler order with position prefixes in their spec names. Keep those prefixes when renaming imported hooks.
- Import stops on an agent whose `mcp_servers` or `mcp_config` holds a literal credential, such as `API_KEY: sk-...`, because specs are committed. Replace it with a `${VAR}` or `$VAR` reference, which OpenHands resolves at load time. References are kept as written.

Import loses these details (none change what OpenHands loads):

- Unnamed `sse_servers` and `shttp_servers` entries are named after the URL host (`docs-example-test`).
- A rule scoped by its folder comes back as the `paths` glob it was widened to.
- An environment spec keeps only `install`. Its name and `terminals` are lost.
