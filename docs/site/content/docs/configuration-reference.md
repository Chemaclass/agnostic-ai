+++
title = "Configuration reference"
description = "Every agnostic-ai.yaml key: sources, outputs, model tiers, lint budgets, coverage notes, path rules, and layers."
weight = 131

[extra]
nav_title = "Configuration reference"
group = "Reference"
+++

# Configuration reference

See [Configuration](@/docs/configuration.md) for commonly changed keys and examples.

## `memory`

`memory.personal` sets where the `memory` built-in keeps personal memory. It is one user's choice, so set it in `agnostic-ai.local.yaml`; in `agnostic-ai.yaml` it fails as AAI-004.

| Value | Personal memory folder |
|-------|----------------|
| `checkout` (default) | `.agnostic-ai/local/memory/` in each checkout. |
| `repo` | `~/.agnostic-ai/local/memory/<repository name>-<hash>/`, one folder that every worktree of the repository shares (under `$AGNOSTIC_AI_HOME` when set). |

```yaml
# agnostic-ai.local.yaml
memory:
  personal: repo
```

In a Git project with managed ignores, [`init --memory`](@/docs/cli-reference/start.md#init) writes `memory.personal: repo` to a new `agnostic-ai.local.yaml`.

See [one store per repository](@/docs/memory.md#one-store-per-repository) for what sync writes and which tools can save there.

## `sources`

Sync skips missing directories. Paths follow the [path rules](#path-semantics). A source root can be a directory symlink (macOS, Linux) or junction (Windows); sync does not follow links to folders below it. A spec file may be a link only when it leads inside the project or inside its source root: sync stops on one that leads elsewhere, or into a `.git` folder, and names the link and its target. Review `@path` lines follow the same rule, and so do the `@path` lines that [`sync.resolve-imports: inline`](@/docs/sync-settings.md#syncresolve-imports) copies, except that those may leave the project by their spelling, with `..` or an absolute path, though not through a link, into a Git folder, or outside every Git work tree unless [`sync.allow-outside-folders`](@/docs/sync-settings.md#syncallow-outside-folders) lists the folder. Spec files in the personal `.agnostic-ai/local/` folder follow it too, whether or not Git tracks them: to reuse a personal spec kept outside the project, copy it in, link the whole folder (`.agnostic-ai/local`, or a source folder such as `.agnostic-ai/local/rules`) and list the folder it leads to under [`sync.allow-outside-folders`](@/docs/sync-settings.md#syncallow-outside-folders), or keep it in your [user configuration](#global-configuration). The instructions files `.agnostic-ai/AGNOSTIC_AI.md` and `.agnostic-ai/local/AGNOSTIC_AI.md` follow the same rule in every command that reads them: a link that leads outside the project stops sync, while a link inside the project, or a file in a `.agnostic-ai` or `.agnostic-ai/local` folder that is itself a link, still loads. A skill's `agents/openai.yaml` and the hook scripts under `.agnostic-ai/scripts/` follow it as well, and so does the `.agnostic-ai/scripts` folder: sync stops on a script it reaches through a scripts folder linked outside the project. A script that a hook command names by its `.agnostic-ai/scripts/` path must resolve inside the scripts folder, so there a link inside the project stops sync too. The overlay files under `.agnostic-ai/overlays/` follow the rule too, and so does a path inside the project in `outputs.codex.exec-policies-file`, relative or full, which sync also refuses when a linked folder along it leads outside the project. A linked `.agnostic-ai`, `.agnostic-ai/local` or `.agnostic-ai/overlays` folder is the exception there, and so is a full path outside the project, as long as each stays inside the Git repository or a folder [`sync.allow-outside-folders`](@/docs/sync-settings.md#syncallow-outside-folders) lists. Two overlay links do not stop sync: it leaves the hook order file `claude.settings.hook-events.json` unread, and never copies a helper file (`.agnostic-ai/overlays/<tool>/<file>`) that is a link. It stops on a helper folder linked outside the project. Every file this rule covers is also refused when it is itself a link to a file Git ignores, such as `.env`, unless Git ignores the link too, as it does for an untracked link in `.agnostic-ai/local/` or in an installed pack. Git is asked about the link and its target under the names the disk lists, so a target spelled in another letter case, or with a look-alike letter that a case-insensitive disk opens as the ignored file, is refused too. A link the Git index holds is never the exception, even where Git reports it as ignored: Git on macOS does so for a link committed under a name with decomposed accents, such as `café.md` from a Linux commit, once an ignore line matches it. A tracked file is never ignored, and outside a Git work tree, or without Git, no file is. A file your own ignore rules (`core.excludesFile` or `.git/info/exclude`) ignore stays ignored even when a committed `.gitignore` re-includes it, or a folder above it, with a `!` line, since a cloned repository could otherwise hand sync a file you ignore everywhere, such as `.env`. Git is asked only when the spec folders hold links to files, once per repository for all of them. When Git runs inside a work tree but cannot answer, as in a checkout another user owns (`safe.directory`) or from a folder it reads as a bare repository, sync stops and says Git could not check the file. `lint` reports each file sync stops on this way as [LINT053](@/docs/cli-reference/lint-codes.md).

Apart from the scripts folder, the rule covers files, not folders. Sync reads a source folder wherever its `sources` path or a folder link leads inside the project's Git repository, and the same holds for a linked `.agnostic-ai`, `.agnostic-ai/local`, `.agnostic-ai/overlays` or pack folder (`.agnostic-ai/packs/<name>`), so a project in a subfolder of a larger repository can read a sibling folder that Git tracks in full. Sync stops on a folder outside the project folder that holds a file Git does not track, and on one that leads outside the repository, with a `..` path, a full path or a link, and names the folder and where it leads. A worktree or a second checkout that shares its specs through such a link loads once you list the shared folder under [`sync.allow-outside-folders`](@/docs/sync-settings.md#syncallow-outside-folders) in your user-level config.

| Field | Default | Description |
|-------|---------|-------------|
| `agents` | `agents` | `*.md` agent specs. |
| `skills` | `skills` | `*.md` skill specs (or nested `<name>/SKILL.md`). |
| `rules` | `rules` | `*.md` rule specs. |
| `hooks` | `hooks` | `*.yaml` hook specs. |
| `mcps` | `mcps` | `*.yaml` MCP server specs. |
| `commands` | `commands` | `*.md` saved prompts. |
| `settings` | `settings` | `*.yaml` permissions and defaults. |
| `reviews` | `reviews` | `*.md` review guidance. |
| `environments` | `environments` | `*.yaml` worktree and sandbox setup. |
| `ignore` | `ignore` | `*.md` context exclusion patterns. |

## `outputs`

`outputs.<target>.*` overrides where one target writes. An unknown field fails with AAI-004. Each target page lists its keys and defaults, starting at the [targets index](@/docs/targets/_index.md). [Claude Code](@/docs/targets/claude-reference.md#claude-settings) and [Codex](@/docs/targets/codex-reference.md#codex-config) also accept settings blocks.

```yaml
outputs:
  claude:
    rules-dir: .claude/rules
  cursor:
    mcp-file: .cursor/mcp.json
```

Special keys:

| Key | Effect |
|---|---|
| `outputs.<target>.agents: skill` | Writes agents as on-demand skills on Amp, Crush, Warp, and Zed, which have no subagents ([agents as skills](@/docs/spec-format/agents.md#agents-as-skills)). |
| `outputs.<target>.provenance-header: false` | Drops the `Generated by agnostic-ai` line from that target's files. A shared root file such as `AGENTS.md` drops it only when every target that reads it sets the key. |
| `outputs.trae.rules-mode: entry-point` | Says Trae's **Include AGENTS.md in the context** switch is on, so Trae loads each always-on rule from `AGENTS.md` once ([Trae](@/docs/targets/trae.md#loading-and-limits)). |
| `nested-glob-rules`, `exec-policies-from-permissions` (Codex) | Change how rules and permissions are written ([Codex config keys](@/docs/targets/codex-reference.md#config-keys)). |

`outputs.copilot.setup-file` overrides where sync writes an opted-in [Copilot setup workflow](@/docs/targets/copilot-reference.md#cloud-setup-steps) for inspection. Copilot reads the workflow from `.github/workflows/copilot-setup-steps.yml` on the default branch.

## `models`

Name each model role (a tier) once, then use the name in specs instead of a vendor's model id.

```yaml
models:
  frontier: {claude: fable,  codex: astra, effort: xhigh,  description: "for ambitious, open-ended work"}
  strong:   {claude: opus,   codex: sol,   effort: high,   description: "for everyday coding"}
  balanced: {claude: sonnet, codex: terra, effort: medium, description: "when strong breezes through the task"}
  fast:     {claude: haiku,  codex: luna,  effort: low,    description: "for lookups and high-volume subagents"}
```

An agent with `model: fast` gets `haiku` (Haiku 5.5 today) in Claude Code and `gpt-6-luna` in Codex, both at `low` effort. Other targets keep their default model. Skills, commands, and settings specs name tiers the same way. To pin a Claude version, write the exact id, such as `claude: claude-haiku-5-5`.

| Tier key | Value |
|----------|-------|
| A target name | That target's model id. |
| `default` | The model id for each target the tier does not name. |
| `effort` | One effort for every target, or a per-target map such as `{claude: xhigh, codex: high}`. |
| `description` | When to use the tier, in one line. Write the joining word yourself, such as `for` or `when`. |

Per-spec overrides and which value wins: [model tiers](@/docs/spec-format/agents.md#model-tiers). `agnostic-ai explain <spec>` shows the model and effort each target gets, and how an alias resolved.

<details>
<summary>Details: tier rules</summary>

- A `model` that names no tier stays a literal model id.
- A tier with only `effort` keeps each tool's default model.
- A tier with neither a model nor `effort` fails to load. A `description` alone does not make a tier.
- Any other key that names no target fails with AAI-004, naming the closest target.
- `lint` warns when a spec names a tier with no entry and no `default` for a target that writes the spec.
- `lint` warns with LINT025 when a tier is named like a Claude model.
- `lint` warns with LINT026 when a tier's `default` is a Claude model another target cannot load.
- A tier in `agnostic-ai.local.yaml` replaces the whole shared tier of the same name, `description` included.
- `import` leaves out a native settings effort that a tier named in the settings specs gives that tool, so a later change of the tier's `effort` reaches the tool. Other values follow the [effort import rules](@/docs/spec-format/settings-reference.md#effort-by-target).
- The [user source config](#global-configuration) accepts the key too.

</details>

<details>
<summary>Details: Codex aliases</summary>

Claude Code resolves `opus`, `sonnet`, `haiku`, and `fable` itself. Codex takes only exact ids, so agnostic-ai resolves these aliases when it writes Codex files:

| Codex alias | Model id |
|-------------|----------|
| `sol` | `gpt-6.2-sol` |
| `luna` | `gpt-6-luna` |
| `astra` | `gpt-6.3-astra` |
| `terra` | `gpt-6.1-terra` |

- An alias works anywhere Codex reads a `model`: a tier, `model.codex`, a shared `model`, or a settings spec.
- `x-codex.model` is written as given.
- Each release pins the ids. When an upgrade changes one, the next `sync` prints `note: codex: sol now resolves to <new id> (was <old id>)` once.
- `import codex` keeps the alias when a native file still holds an id it had in an earlier release. After a sync that wrote the current id, such an id is a hand edit, and import reads it as an exact id.

</details>

<details>
<summary>Details: the tier line in instructions files</summary>

Sync lists each tier that has a `description` on one line in the instructions every tool loads, sorted by tier name. The example above gives:

``Model tiers: `balanced` when strong breezes through the task; `fast` for lookups and high-volume subagents; `frontier` for ambitious, open-ended work; `strong` for everyday coding.``

- A tier without a `description` is left out. With no described tier, files do not change.
- The line goes into each tool's [entry-point file](#entry-point-files) after your instructions, Junie's `.junie/AGENTS.md`, a `rules-file` that is the tool's entry point, and the managed block `sync --scope user` writes.
- A tool with no root instructions file from sync, such as Cursor, Continue, or Grok in a project, sees the line only in a file another target writes, such as `AGENTS.md`.
- `import` drops the line.
- The description and the tier name must fit on one line. They cannot hold a backtick, `<!--`, or `-->`.
- Releases before 0.94.0 reject the `description` key as an unknown target.

</details>

## `import`

### `import.codex.shred`

Sets how `agnostic-ai import codex` treats a nested `AGENTS.md`. The root file always imports into `.agnostic-ai/AGNOSTIC_AI.md`.

| Value | Behavior |
|-------|----------|
| unset | Default. A hand-written file becomes one rule with its full body. A file `sync` wrote splits back into the rules it came from. |
| `true` | One rule spec per `##` heading, also for a hand-written file. |
| `false` | One rule spec per `AGENTS.md`, with the full body as written. |

```yaml
import:
  codex:
    shred: false
```

## `lint`

Set limits on text loaded in every session. `agnostic-ai lint` warns when a limit is exceeded; `lint --strict` exits 1.

| Key | Default | Effect |
|-----|---------|--------|
| `instructions-words` | `2000` | Words one target loads every session: entry-point file, always-on rule files, and skill and agent descriptions (LINT011). |
| `description-chars` | `1024` | Characters in one skill or agent description (LINT012). A skill description past 1024 still warns under a higher value. |
| `codex-chain-bytes` | `32768` | Bytes of `AGENTS.md` Codex reads for one directory: the root file plus each scoped file down to it, review sections included (LINT011). |

```yaml
lint:
  instructions-words: 3000
  description-chars: 500
  codex-chain-bytes: 24576
```

- A missing key or `0` keeps the default. A negative value fails as AAI-004.
- The defaults follow vendor limits: Claude Code's [200 lines](https://code.claude.com/docs/en/memory) for `CLAUDE.md`, and the [Agent Skills specification](https://agentskills.io/specification) for descriptions.
- Whatever the word budget, lint also warns past Codex's [32 KiB](https://developers.openai.com/codex/guides/agents-md) `AGENTS.md` cap, Antigravity's [24,000-byte](https://antigravity.google/docs/rules) rule cap, and Qoder CLI's [`AGENTS.md` and rule file caps](https://docs.qoder.com/cli/memory) (24 KiB, 8 KiB per rule file, 16 KiB of rules combined).
- The [user source config](#global-configuration) accepts the key too.
- See [`lint`](@/docs/cli-reference/check.md#lint).

## `doctor`

### `doctor.check-references.ignore` {#doctorcheck-referencesignore}

Link destinations [`doctor --check-references`](@/docs/cli-reference/doctor.md#doctor) never reports as broken.

```yaml
doctor:
  check-references:
    ignore:
      - url                # exact destination, as written in the source Markdown
      - gcp-url
      - "*-placeholder"     # glob; `*` stays inside one path segment
```

An entry is the destination text as written, such as `url` for `[Logs](url)`, or a `path.Match` glob, as in [`sync.unmanaged`](@/docs/sync-settings.md#syncunmanaged).

## `on-unsupported`

Applies when a tool does not support a spec kind, such as `hooks` for Jules or project-level `mcps` for Cline.

| Value | Behavior |
|-------|----------|
| `warn` | Default. Log to stderr and continue. |
| `error` | Fail the sync. |
| `silent` | Skip without logging. |

Any other value fails with AAI-004.

It also covers imported Claude hook root references that cannot be translated. See [project-root paths](@/docs/spec-format/hook-reference.md#imported-project-root-paths).

## Coverage notes

`sync` prints a `note:` line when a tool does not write specs of a kind you have, because it needs an opt-in key or has no files for them:

```
  note: 1 agent reaches warp only via outputs.warp.workflows-dir
```

Setting the named key clears the note. `sync -vv` shows every note.

| Target | Kind | Set this to write them |
|--------|------|------------------|
| `gemini` | skills | `outputs.gemini.emit-skills-as-commands` |
| `opencode` | skills | `outputs.opencode.emit-skills-as-commands` |
| `warp` | agents | `outputs.warp.workflows-dir` |
| `aider` | agents, skills | `outputs.aider.rules-file` |
| `zed` | hooks | `outputs.zed.tasks-file` |
| `kilo` | agents with `tools` | None. Use `x-kilo: {permission: {...}}`. |
| `gemini` | agents with `tools` beyond Read/Write/Edit/Bash/Grep/Glob/WebFetch/WebSearch | None. Use `x-gemini: {tools: [...]}` or drop `tools`. |
| `crush` | unknown hook events | Use one of the [13 native lifecycle events](@/docs/targets/crush-reference.md#hooks). Matchers require a tool event. |
| `augment` | hooks on an event Auggie never fires, such as `UserPromptSubmit` | Use one of its [seven events](@/docs/targets/augment.md#hooks), or `x-augment: {event: PromptSubmit}`. |

## `coverage`

These keys accept coverage notes or make them fail sync. `on-unsupported: error` never fails on a note. Both keys are project-only: `sync --scope user` warns about a `coverage:` key in the home config and ignores it.

```yaml
coverage:
  fail-on-notes: true
  accept:
    - target: codex
      kind: agents
      field: tools
      reason: Codex limits come from sandbox_mode; tools stays portable for other targets.
    - target: [codex, gemini, cursor]
      kind: skills
      field: argument-hint
      reason: Only Claude Code shows the hint.
```

### `coverage.fail-on-notes` {#coveragefail-on-notes}

Default `false`. When `true`, every form of `sync` fails on each coverage note that names a target and is not accepted. That includes `--dry-run`, `--watch`, `--json`, `--check`, and `--plan`.

- Sync prints the notes, even under `-q`.
- Sync rolls back the writes.
- Notes tied to an output count an entry once when at least one destination is managed. For user-owned paths, see [`sync.unmanaged`](@/docs/sync-settings.md#syncunmanaged).

### `coverage.accept` {#coverageaccept}

List each note the project accepts and the reason. Each entry names one note with exactly one of `field`, `via`, or `surface`.

| Field | Required | Description |
|-------|----------|-------------|
| `target` | yes | One target name, or a list. A name must be a built-in target or listed in `targets`. |
| `kind` | yes | `agents`, `skills`, `rules`, `hooks`, `mcps`, `commands`, `settings`, `reviews`, `environments`, or `ignores`. |
| `field` | one of three | Matches "`<field>` on N specs has no effect on `<target>`" notes for that field, whatever the reason. |
| `via` | one of three | Matches "N specs reach `<target>` only via `<via>`" notes, and "only in the source dir (`<via>`)" notes, with that exact text. |
| `surface` | one of three | Matches "N specs reach `<target>` but not `<surface>`" notes with that surface. |
| `reason` | yes | Why the note is expected. `sync -vv` prints it. |

- An accepted note no longer prints on `sync`, and `fail-on-notes` ignores it.
- `sync -vv` shows it as `accepted:` with its reason.
- `doctor` counts it, and `doctor --json` reports `coverage_accepted`.
- `lint` warns with LINT024 when an entry matches no note on one of its targets.
- Config loading fails on an unknown target, a repeated entry, or an entry with no `field`, `via`, or `surface`.

<details>
<summary>What coverage.accept cannot match</summary>

Notes that start with a target name, such as `note: codex: outputs.codex.config.notify is not written`, cover the whole setup. `coverage.accept` cannot match them, and `fail-on-notes` ignores them. A failure from `on-unsupported: error`, such as a Claude model name on another target, is not a note either.

</details>

## Watched inputs

`sync --watch` runs again when the config, sources, local specs, or overlays change. See [watch mode](@/docs/cli-reference/sync.md#watch-mode) for the full list. Overlays in `.agnostic-ai/overlays/` hold keys that specs do not cover, such as Claude `statusLine` or Codex `[history]`.

## Path semantics

- Relative `sources` and `outputs` paths start at the directory holding `agnostic-ai.yaml`.
- Absolute `sources` paths are used as written.
- Sync creates output directories as needed and overwrites existing files.
- A spec or MCP server named `.git` fails to load.

<details>
<summary>Details: keeping writes inside the project</summary>

- `outputs` paths and `gitignore.path` must stay inside the project and out of `.git/`, so a cloned repository cannot make sync write elsewhere.
- The config fails to load when one of them climbs above the project root or points into `.git/`.
- Sync stops before writing to an absolute `outputs` path outside the project.
- `gitignore.path` must be relative. `.git/info/exclude` is its one `.git/` exception.
- A `sync.unmanaged` entry that climbs above the project root fails to load. A leading `/` anchors an entry at the project root.
- Sync skips a `.agnostic-ai/.sync-state` entry outside the project or inside `.git/`, names it in a warning, and never removes or changes that file.
- Project sync refuses to write or remove through a link that leads outside the project or into a `.git` folder, and names the link.
- A link that stays inside the project, such as `CLAUDE.md` linked to `AGENTS.md`, still works.
- `sync --scope user` follows linked dotfiles as before.
- A linked `.agnostic-ai` folder keeps the sync lock and ledger only when it holds `AGNOSTIC_AI.md`.
- Every Git call the CLI makes turns off `core.fsmonitor` and `log.showSignature`, so reading a cloned repository starts no program its Git config names.
- A source root can be a directory symlink (macOS, Linux) or junction (Windows). Sync does not follow links to folders below it, and stops on a spec file that links outside the project and its source root.
- Sync does not check where a source folder itself leads: a `sources` path or a folder link may point outside the project. See [`sources`](#sources).
- Every command that loads the config, and the approvals check, stops when `agnostic-ai.yaml`, `agnostic.config.yaml` or `agnostic-ai.local.yaml` is a link leading outside the project or into a `.git` folder, and names the link and its target before it parses the file. A config file linked to another file inside the project still loads.

</details>

<details>
<summary>Details: Windows file names with a colon</summary>

- Windows stores a file whose name holds a colon as a hidden stream of the file named before the colon. So sync refuses to write such a file on Windows.
- Qwen Code and Gemini CLI turn each colon in a command name into a folder. A command named `git:commit` syncs as `git/commit.md` and `git/commit.toml`.
- `import qwen` and `import gemini` read a file in a subfolder back as `git:commit`.
- Every other target writes a command named `git:commit` as `git-commit` ([commands](@/docs/spec-format/commands.md#output)). A target that writes another kind's name as one file refuses the write, such as Continue for assistants. `sync --check` and `--dry-run` report the same refusal.
- The next sync removes a colon file an older release wrote.
- Windows can leave an empty file named `git` beside it. Gemini CLI sync removes it to make the `git` folder. For other targets, delete it yourself.
- Gemini CLI sync stops and names a `git` file that holds content when no colon output in the last sync explains it, or when you edited its old colon file. Copy any text you need, delete `git`, and sync again.
- On Windows, import refuses an MCP server or other spec whose file name would hold a colon, such as a server named `ns:tool`, and names the file.
- `import --scope user` skips such a server with a warning that names the home config file.
- Rename the server before you import it. Continue needs the rename too, since sync writes `.continue/mcpServers/<name>.yaml`.
- An older release reported such an import as done and may have left an empty file such as `.agnostic-ai/mcps/ns`. Delete it.

</details>

## Entry-point files

`sync` copies `.agnostic-ai/AGNOSTIC_AI.md` into one root entry-point file per enabled tool ([per-target table](@/docs/target-behavior.md#entry-point-files)).

- Put the instructions every tool shares in this file. Every session loads it, so keep it to what an agent cannot infer from the code.
- Rules, agents, and skills stay in their own `sources` folders.
- `.agnostic-ai/local/AGNOSTIC_AI.md` [extends the body](@/docs/local-overrides.md#extend-the-instructions) on one machine.
- A [model tier](#models) with a `description` adds one line after the body.
- Sync never overwrites `AGNOSTIC_AI.md`. It overwrites only the root entry points.
- If the file is missing, sync creates it with one line saying the tool files are generated from `.agnostic-ai/`.
- An earlier release may have left the old long default text. `doctor` points it out. Replace it with your own instructions.

<details>
<summary>Details: legacy merged rules file</summary>

`outputs.<target>.rules-file: <path>` restores the legacy layout. The adapter writes one merged document at `<path>`, including the built-in skill instructions.

- Two adapters writing different content to one path fail unless you set `sync.collision-policy: prefer-spec`.
- When `<path>` is the target's own entry-point file (`outputs.claude.rules-file: CLAUDE.md`), sync skips the pointer body.
- Any other path keeps the entry-point file. For `claude`, the pointer body also gains an `@<path>` import.
- These targets write it: `aider`, `amp`, `antigravity`, `augment`, `claude`, `codex`, `copilot`, `gemini`, `goose`, `kimi`, `opencode`, `pi`, `qwen`, `vibe`, `warp`, and `zed`.
- On any other target sync ignores the key and `lint` warns with LINT062. The target keeps its entry-point file and rules as if the key were unset.

When `<path>` is also the instructions file sync writes for another enabled target, sync writes that instructions file there instead of the merged one. The merged file holds neither the `AGNOSTIC_AI.md` body nor the other target's rules, so it never wins.

- If the target still reads that file (as its own entry point, or through Claude's `@<path>` import) and the other target's version carries all its rules, as Amp's `AGENTS.md` does, sync keeps writing that instructions file.
- Sync then notes that the key has no effect, and `lint` warns with LINT063.
- A run of that target alone, such as `sync --target codex`, writes the same file.
- Otherwise the rules are lost, as with `outputs.codex.rules-file: AGENTS.md` next to Cline. `sync` stops with [AAI-102](@/docs/errors.md#aai-102-targets-emit-to-the-same-output-path) and `validate` reports it.

</details>

### Per-target paragraphs

`.agnostic-ai/AGNOSTIC_AI.md` accepts the `::target`, `::targets`, and `::end` fences from [spec bodies](@/docs/spec-format/shared-features.md#per-target-body-fences), with the same rules for shared entry-point files.

- `validate` flags a fence that names an unknown target or one that reads no entry-point file.
- [import](@/docs/cli-reference/import.md#files-and-source-order) explains how a fenced source is read back.

## Layered specs

Specs load from four layers, lowest first. A higher layer overrides a spec with the same kind and name. A new name adds a spec. `agnostic-ai list` shows each spec's layer.

| Layer | Root | Loaded when |
|-------|------|-------------|
| `builtin` | bundled specs | enabled with `builtins` |
| packs | `.agnostic-ai/packs/` from `agnostic.packs.lock` | packs are installed |
| `project` | `agnostic-ai.yaml` `sources` paths | always |
| `local` | `<project>/.agnostic-ai/local` | directory exists |

- The `local` layer merges into the shared spec field by field ([local overrides](@/docs/local-overrides.md#override-fields)).
- Only `project` uses custom `sources` paths.
- `$AGNOSTIC_AI_HOME` is not a project layer.

## User configuration {#global-configuration}

`agnostic-ai sync --scope user` installs your own instructions, skills, hooks, settings, agents, and MCP servers for every project. It reads `~/.agnostic-ai/`, not the current project's specs. [User configuration](@/docs/global-configuration.md) covers the source layout, target selection, ownership, and recovery.

```bash
agnostic-ai sync --scope user --only claude,codex --dry-run
agnostic-ai sync --scope user --only claude,codex
agnostic-ai sync --scope user --only claude,codex --check
```

### Shared names {#global-shared-names}

A home skill can hide a project skill with the same name. See [shared names](@/docs/global-configuration-reference.md#global-shared-names).

### Default model and effort {#global-default-model-and-effort}

Home settings specs set user defaults. See [user settings](@/docs/global-configuration-reference.md#global-default-model-and-effort).

### MCP servers {#global-mcp-servers}

See [user MCP servers](@/docs/global-configuration-reference.md#global-mcp-servers).
