+++
title = "Amp native reference"
description = "Native field mappings, output keys, and import coverage for amp."
weight = 101

[extra]
nav_title = "Amp reference"
group = "Reference"
+++

# Amp native reference

Start with the [Amp setup](@/docs/targets/amp.md).

## Native mappings

### Rules

- Root rules go into `AGENTS.md`. Scoped rules use `<scope>/AGENTS.md`.
- See [directory-specific instructions](@/docs/scoped-context.md) for how other tools read them.
- Amp also includes `.claude/rules/` at the workspace root ([AGENTS.md page](https://ampcode.com/docs/customize/agents-md)). A rule synced to both `claude` and `amp` reaches Amp twice, from `AGENTS.md` and from `.claude/rules/`. Amp documents no dedupe for rules, unlike skills.

### Skills

Skills use [Amp's native layout](https://ampcode.com/docs/customize/skills), with `name` and `description` in frontmatter. Bundled files are copied unchanged.

- Amp [replaced custom slash commands with skills](https://ampcode.com/news/slashing-custom-commands), so skills are no longer written as `.agents/commands/skill-<name>.md`.
- Amp has no user-only skill. It [removed user-invokable skills](https://ampcode.com/news/neo) on 2026-05-06, and the model decides when to load every skill. So `disable-model-invocation` is dropped with a note, and commands are skipped.
- Any `x-amp` key passes through.
- `x-amp.mcpServers` ties MCP servers to one skill and hides their tools until it loads. Amp recommends this over user settings ([Amp skills docs](https://ampcode.com/docs/customize/skills)). A sibling `mcp.json` also works; frontmatter wins.
- Amp also loads `.claude/skills/`, `~/.claude/skills/`, and `~/.claude/plugins/cache/`. The first skill with a given `name` wins, and `.agents/skills/` comes before `.claude/skills/` ([skill order](https://ampcode.com/docs/customize/skills)).
- A skill synced to both `claude` and `amp` loads once. A skill for `claude` only still loads.
- A skill with the same name in `~/.config/agents/skills/`, `~/.agents/skills/`, or `~/.config/amp/skills/` hides the project skill. `~/.claude/skills/` does not.

Skill-loading settings ([settings schema](https://ampcode.com/cli-settings.schema.json)), set with `x-amp` on a settings spec. None has a portable field.

| Setting | Effect |
|---|---|
| `amp.skills.disableClaudeCodeSkills` | Skips the Claude Code directories |
| `amp.skills.disableGlobalAgentsSkills` | Skips `~/.config/agents/skills/` and `~/.agents/skills/` |
| `amp.skills.path` | Adds directories, separated by colons or semicolons |

### Agents

No native agent output. The default writes no agent file. `outputs.amp.agents: skill` converts the prompt to a skill.

- Amp [removed custom commands](https://ampcode.com/news/slashing-custom-commands), so sync no longer writes `.agents/commands/<name>.md` and removes old ones.
- With `outputs.amp.rules-file` set, agent bodies reach Amp in the combined document. Otherwise Amp gets only the entry-point pointer to the source specs, and sync says so.
- By default, agents do not go to `.agents/skills/<name>/SKILL.md`. Other tools share that tree, so an agent would duplicate the spec and overwrite a skill of the same name.
- Amp's native agent API (`amp.createAgent(...)`, `amp.registerAgentMode(...)` in [plugins](https://ampcode.com/docs/customize/plugins)) works only in code.

### Commands

Not supported.

- Commands register in plugin code via `amp.registerCommand(...)` ([Amp docs index](https://ampcode.com/llms.txt)).
- A command spec for amp is skipped with a warning (`on-unsupported: warn` by default).
- `.agents/checks/` is gone from Amp's docs, so there is no review output either.

### MCP

Servers go under `amp.mcpServers` (one dotted key, not a nested object).

- Stdio writes `command`, `args`, `env`. Remote entries write `url`, `headers`, an optional `transport` (`http`, `sse`, or `http-first`), and the native OAuth client ID, authorization URL, token URL and scopes when set. Import keeps these fields. Other fields go through `x-amp`.
- `x-amp.includeTools` limits the tools a server exposes (tool names or globs, [Amp skills docs](https://ampcode.com/docs/customize/skills)). Amp recommends fewer tools for better model performance. It stays under `x-amp` because Amp's MCP page does not mention it.
- Sync changes only `amp.mcpServers`. Other keys (theme, editor settings) stay.
- Workspace MCP servers need approval. The CLI asks when it first finds one, and [orbs](https://ampcode.com/docs/customize/mcp#mcp-in-orbs) ask separately.
- An orb approval can cover later orbs, yours or (from a workspace admin) every member's, until a synced change to that server's entry makes orbs ask again.

### Settings

**Amp does not read portable settings.** Each sync reports unsupported `permissions.allow`, `permissions.deny`, `permissions.ask`, and `model`. Your portable deny list is not enforced. Only `x-amp` keys, in Amp's spelling, are written.

- Sync and import use `.amp/settings.json` when it exists, then an existing `.amp/settings.jsonc`. When neither exists, sync creates `.amp/settings.json` as needed. Set `outputs.amp.mcp-file` to choose another path. Amp searches for [workspace settings](https://ampcode.com/docs/cli/settings) up to the repository root.
- Workspace settings override user settings, except `amp.keymap`: user keymap entries override workspace ones.
- MCP servers and settings are merged in one write. Every other key stays.
- **`allow` and `ask` cannot be written.** Amp's [settings schema](https://ampcode.com/cli-settings.schema.json) has no tool allow-list. `amp.tools.disable` only disables, and `amp.mcpPermissions` matches MCP servers, not tools, and workspace settings cannot set it. Amp [does not ask for approval by default](https://ampcode.com/docs/tools) and points to a [permissions plugin](https://ampcode.com/docs/customize/plugins#example-plugin-permissions).
- `model` has no key: Amp picks models through its [model selector](https://ampcode.com/docs/model-selector).
- **Portable `deny` is not enforced.** `amp.tools.disable` takes native tool names, `builtin:toolname`, and `*` patterns. Run `amp tools list`, then copy the names to disable into `x-amp.amp.tools.disable`. Use names from your installed version: a name Amp does not recognize leaves the tool available.
- **Seven keys do nothing in workspace settings.** Amp ignores `amp.url`, `amp.proxy`, `amp.runner.env.enabled`, `amp.dangerouslyAllowAll`, `amp.mcpPermissions`, `amp.mcpTrustedServers` and `amp.workspaces` in `.amp/settings.json`, because anyone who can change a repository could otherwise choose them for you ([Amp settings](https://ampcode.com/docs/cli/settings)). Sync still writes them from `x-amp` and prints a note per key. A committed `amp.mcpPermissions` reject rule or `amp.dangerouslyAllowAll` is not enforced. Set them in your user settings or in managed settings.
- A settings spec cannot set `amp.mcpServers`, because that would replace every server from MCP specs.
- **The nearest file wins, with no merging.** A subdirectory with its own `.amp/` hides the root file for that subtree, for settings and `amp.mcpServers`. Delete the nested `.amp/` or copy the generated keys into it.

### Environments

`install` writes an executable [`.agents/setup`](https://ampcode.com/docs/orbs/customizing). Amp runs it while preparing a project orb or snapshot.

- Amp runs it again when it refreshes a snapshot, so make it safe to repeat.
- Amp stops it after 20 minutes, including the time the project's pre-setup script (set in project settings) takes.
- A shared project snapshot keeps only the `PATH` directories that setup adds through `~/.bashrc` and the other bash profile files. Put aliases, shell functions, or `eval "$(mise activate bash)"` in a hand-written `.agents/resume`.
- Sync does not write `.agents/resume`. Amp runs it after activation and on every wake with thread credentials, outside dependency setup and services.

Named `terminals` write [`.amp/services.yaml`](https://ampcode.com/docs/orbs/portals): services Amp keeps running, apart from the setup script.

- Each service needs `command`.
- Its name uses only lowercase letters, numbers, and hyphens, starts with a letter or number, and has at most 32 characters.
- `x-amp.terminals` can set `cwd`, `port`, `env`, `health`, `portal`, `portals`, `review`, `platforms`.
- `platforms` is an optional list of `linux` or `darwin`. Amp skips a service that leaves out its OS. An empty list is invalid.
- Environment specs merge by top-level field. The last one wins.

<details>
<summary>Old AGENT.md files</summary>

Amp uses `AGENTS.md` (plural). On the first sync after upgrading, a generated `AGENT.md` at the configured root is renamed to `AGENT.md.bak`. A hand-written `AGENT.md` (no `Generated by agnostic-ai` marker) is left alone.

</details>

## Config keys

| Key | Default | Notes |
| --- | --- | --- |
| `outputs.amp.skills-dir` | `.agents/skills` | |
| `outputs.amp.agents` | unset (agents are dropped) | `skill` writes each agent as an on-demand skill. Off, with a note, while another tool with subagents writes the same skills folder; see [agents as skills](@/docs/spec-format/agents.md#agents-as-skills) |
| `outputs.amp.mcp-file` | Existing `.amp/settings.json` or `.amp/settings.jsonc` | Defaults to `.amp/settings.json` in a new project; also carries settings |
| `outputs.amp.setup-file` | `.agents/setup` | |
| `outputs.amp.environment-file` | `.amp/services.yaml` | |
| `outputs.amp.rules-file` | unset | writes legacy joined rules and skips instructions that point to source specs |

`outputs.amp.commands-dir` no longer has an effect.

## Import

`agnostic-ai import amp` reads `AGENTS.md`, skills from `.agents/skills/`, and MCP servers from the active workspace settings file.

- Skill folders are restored in full, with bundled files and executable modes.
- Settings keys are not imported, because none has a portable field.
- An old `.agents/commands/` tree still imports, one agent per file.
