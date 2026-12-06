+++
title = "Import"
description = "Bring existing tool configuration into a project's source specs."
weight = 11

[extra]
group = "Reference"
+++

# Import

## import

Run `import` after `init` to turn existing AI CLI configuration into specs in the `sources:` directories. It writes only those specs. Diff previews hide known [credential values](@/docs/cli-reference/sync.md#credential-previews) on both sides.

```bash
agnostic-ai import claude
agnostic-ai import claude codex   # in order; each adds the sections AGNOSTIC_AI.md lacks
agnostic-ai import all
agnostic-ai import claude codex --dry-run --diff   # review content and conflicts
```

| Flag | Effect |
|---|---|
| `--dry-run` | List every file the import would create or change, without contents, from a temporary copy of the project. Files it would leave as they are count as unchanged. It prints only the plan and warnings, then the command that writes it. |
| `--diff` | With `--dry-run`, show each destination as `create`, `change`, or `unchanged`, its sources, and a unified diff. It names each destination where sources disagree (a source conflict) and the one a real import keeps (the last). It still exits 0. A protected spec still needs `--overwrite`: it shows as `replace`, the last line says the import would stop, and the exit status is 1. |
| `--overwrite` | Replace existing specs with what the tool's files hold. Keys the tool never shows and comments on kept keys stay. `::target` blocks for other tools are lost. |

### Import behavior

`import all` imports each tool it detects. Unedited sync output is skipped, so `import all` right after `sync` changes nothing. An `import` that changes no spec says so instead of listing the sync steps. When another tool has a new or edited file, the command can suggest importing it. `import --scope user [targets]` reads your user config instead.

{% <details summary="import all, entry files, and what user-level import reads"> %}

- `import all` detects tools from config files and directories. A detected tool with no importer prints `skipping <tool>`. `all` cannot combine with other sources.
- A tool file the import reads that is a link leading outside the project, into a `.git` folder, or to a file Git ignores, such as `CLAUDE.md` linked to `.env`, stops the import before it writes anything, as `sync` stops on such a spec. The error names the link and where it leads. This holds for every tool, named or found by `import all`. A link inside the project still imports.
- The check covers the folders and files of every tool, so a bad link in `.claude/` also stops `import cursor`. It also covers file links in a folder an `outputs.<tool>` setting names, such as `agents-dir` or `commands-dir`, and a file setting such as `review-file` that is itself a link, since the importer reads them in place of the tool's own paths. When such a folder is itself a link, a file link inside it may also lead within the folder it points to.
- A linked folder, such as a skills folder shared from your dotfiles, still imports, and links inside it follow the same rule. A folder link into a `.git` folder or to a folder Git ignores stops the import too. So does a spec folder linked into a `.git` folder, such as `.agnostic-ai/rules` linked to `.git`: the import refuses to write there, and `--dry-run` stops with the same message. A skill folder linked outside the project is skipped with a `skipped <path>` note, and so is a command, agent or rule folder under `import all`. A tool folder the repository commits as a link that leads outside the Git repository, such as `.claude` linked to your own `~/.claude`, or a folder an `outputs.<tool>` setting names, such as `skills-dir`, reached through such a link, stops `import`, `import all` included, and `use` before they write anything, since a cloned repository could otherwise have them copy your own files into its specs. The message names the link and [`sync.allow-outside-folders`](@/docs/sync-settings.md#syncallow-outside-folders); list the folder there in `agnostic-ai.local.yaml` to import from it. A link a submodule commits counts as the repository's. A link you made and never committed still imports, as does one only a nested clone the repository does not track commits. A file linked outside the project stays refused, as above.
- Unedited sync output is skipped, so `import all` right after `sync` changes nothing.
- `import all` (and `init --from all`) reads a root `AGENTS.md` last. It adds each `##` section that `.agnostic-ai/AGNOSTIC_AI.md` lacks and reports `merged <n> sections from AGENTS.md`. With no tool detected:
  - A hand-written root `AGENTS.md` becomes `.agnostic-ai/AGNOSTIC_AI.md` (`seeded from AGENTS.md`).
  - A generated one is left alone (`no importable AI CLI configs detected`).
- `import --scope user [targets]` reads your user config from the tools `sync --scope user` writes into `$AGNOSTIC_AI_HOME`: default model, effort, and [voice dictation](@/docs/spec-format/settings.md#voice-dictation) (`settings/imported.yaml`), Claude Code permission rules (`settings/permissions-claude.yaml`), MCP servers (`mcps/<name>.yaml`), and supported [Kiro hook files](@/docs/targets/kiro.md) (`hooks/<name>.yaml`).

{% </details> %}

<details>
<summary>User-level import rules</summary>

- It leaves out anything a home spec provides, `local/` included. Existing specs stay, except for [voice additions](@/docs/spec-format/settings.md#voice-dictation) and new rules appended to `settings/permissions-claude.yaml`.
- Permission rules come only from `permissions.allow`, `ask`, and `deny` in `~/.claude/settings.json`, never managed or project settings. Rules sync recorded there are left out. Rules with credentials or shell syntax it cannot inspect are left out with a warning.
- It skips three kinds of server with a warning that names the server and field: one another tool defined differently (the first tool wins), one it cannot convert, and one with a literal [credential](@/docs/spec-format/mcps.md#what-import-writes). A plain setting such as `NODE_ENV: production` still imports.
- A full `sync --scope user` writes the imported MCP servers to every tool it manages. After a one-tool import, the printed `sync --scope user --target <tool> --check` passes while that tool's files match. When the home `targets` list leaves the tool out, import asks you to add it first. After an import from several tools, it points at `sync --scope user --dry-run`.

</details>

### Keep existing specs

<details>
<summary>Rules for replacing existing specs</summary>

- Replacing a spec with content the tool never read stops the import with [AAI-203](@/docs/errors.md#aai-203-import-would-replace-an-existing-spec), which lists the cases and fixes.
- A spec the tool already reads, unchanged since the last sync or that tool's import wrote it, may be replaced. That is how a native edit comes back.
- `.agnostic-ai/AGNOSTIC_AI.md` never stops the import. In `import claude codex` a later source still replaces an earlier one.
- An equivalent spec keeps its content and modification time. This includes local formatting such as a byte order mark, blank lines before the header, and CRLF line endings. After several sources import one file, only those whose content matches it may re-import without `--overwrite`.
- A sync that keeps edited or unmanaged outputs keeps earlier records for unchanged specs. It does not make changed specs safe to replace.
- A disabled output, a skill asset left out, or settings with no translated fields do not count as read by the tool.

</details>

### Bring tool edits back

<details>
<summary>How edits return to specs</summary>

- Re-importing tool files that still match the last sync keeps the spec exactly as written, including `::target` blocks, `workspaces`, comments, and overlays an older release wrote.
- An edit in a tool's file goes back into the spec. The spec keeps frontmatter keys the tool never shows (such as `workspaces` for Claude) and comments on kept keys, with `--overwrite` too. A spec with `::target` blocks stops with AAI-203 instead.
- An agent, command, or settings spec without a `model` gets the imported tool's model as a [map per target](@/docs/spec-format/agents.md#per-target-model-and-effort), such as `model: {codex: gpt-5.5}`. Other tools keep their own default. Goose and OpenHands share one agent file, so their model goes to both. A body-only edit of a native file never changes the spec's model, and a command format without a `model` key, such as Trae's or Qoder's, never changes it. A re-import changes only the importing tool's entries, and only when the native model differs from what sync gives that tool. A shared model that other tools also read becomes the map's `default`. Deleting the model from one tool's file keeps a shared model for the others and writes `x-<tool>: {model: null}`. `inherit`, a [tier](@/docs/spec-format/agents.md#model-tiers) name, and a skill's `model` stay as written, and `import claude` scopes only Claude model names.
- When an agent's `effort` or `model` is a [map per target](@/docs/spec-format/agents.md#per-target-model-and-effort), import changes only the imported tool's entry. A value the map already gives that tool leaves it as written, and a scalar stays a scalar. A deleted native key removes that tool's entry, and the whole key when none is left. If the map's `default` still gives that tool a value, import also writes `x-<tool>: {effort: null}` (or `model: null`) so the next sync does not write it back. A `model` that is a [tier](@/docs/spec-format/agents.md#model-tiers) name in the map's `default` counts as the tier's model for that tool, so only a different native model adds an entry, written as the native name. A spec with `x-<tool>.model` keeps its map, and Codebuddy writes the native model under `x-codebuddy.model`. Trae does not show a shared `model`, so deleting its native line keeps the entry; a model shown again drops the marker like any other tool.
- A skill or agent spec keeps keys the tool has no place for, such as Cursor's `argument-hint`. Deleting a key the tool does write reaches the spec: removing `model` from a Qoder agent removes it there. Rules are rebuilt from the native file.

</details>

### Files and source order

<details>
<summary>Source paths, entry points, and valid sources</summary>

- A source folder that leads outside the project's Git repository, by a `..` path, an absolute path or a link, stops `import`, `import --dry-run` and `use` before they write anything, `use`'s edit of `targets` included. The message names the folder and [`sync.allow-outside-folders`](@/docs/sync-settings.md#syncallow-outside-folders); list the folder there in `agnostic-ai.local.yaml` to import into it. A sibling folder in the same repository, as a monorepo subproject uses, imports as before. A project with no Git repository imports into a folder outside it only when your user-level config lists the folder ([without Git](@/docs/sync-settings.md#syncallow-outside-folders-without-git)).
- An absolute source path keeps its own destination. Links at the destination are kept, also in dry-run. A dangling link fails with its path. A conflict or interrupt restores writes made through symlinks and hard links.
- `--dry-run` stops where the import stops on a file that is a link leading outside the project: one it reads, such as `.agnostic-ai/AGNOSTIC_AI.md` or a native instructions file, and one it would write through, such as an overlay. It stops with the import's message and exit code, and names the file as the import does. A spec the import neither reads nor writes does not stop it. The plan never shows the linked text.
- The search for nested config skips git-ignored directories, directories with their own `.git`, and `node_modules/`. It does not follow a folder link, so `--dry-run --diff` shows no file it would find only through one, such as an `AGENTS.md` in a folder outside the project.
- `--dry-run` never opens a named pipe, a socket or a device such as `/dev/zero`, even through a link. The copy it runs in holds a link to one as a link to nothing, so the preview ends as the import does when no importer reads it.
- On Linux and macOS, a file or folder you cannot read stops `--dry-run` only when the import reads it, with the same message. The copy holds it empty and unreadable, so no text of it reaches the plan.
- On Linux and macOS, a folder or file you cannot write stops `--dry-run` where the import stops on it, with the same message: the copy takes your project's modes before the import runs, and takes the project lock first, as `import` does.
- Each source adds to `.agnostic-ai/AGNOSTIC_AI.md` the sections of its top-level instructions file that it lacks. A fenced `AGNOSTIC_AI.md` stays when the entry point matches what sync would write from it. Otherwise import overwrites it and warns.
- If another entry point holds different hand-written content (an `AGENTS.md` next to `CLAUDE.md`), import warns that `sync` would overwrite it. Merge it into `.agnostic-ai/AGNOSTIC_AI.md` first. `import all` merges a root `AGENTS.md` itself, and there is no warning for a file a later source of the same run merges.
- Valid sources: `claude`, `codex`, `cursor`, `aider`, `amp`, `warp`, `gemini`, `copilot`, `opencode`, `zed`, `antigravity`, `continue`, `cline`, `windsurf`, `junie`, `trae`, `kiro`, `crush`, `qoder`, `kilo`, `goose`, `factory`, `openhands`, `augment`, `ellipsis`, `codebuddy`, `grok`, `kimi`, `pi`, `qwen`, `vibe`, plus `all`. Letter case is ignored, and a name one typo from a source gets it as a suggestion. `jules` supports sync but not import.

</details>

Each [target page](@/docs/targets/_index.md) lists what `import <target>` reads. See [Claude import](@/docs/targets/claude-reference.md#import) for what `import claude` leaves in place.

### Filename prefix reclassification {#filename-prefix-reclassification}

`import cline`, `import windsurf`, `import trae`, `import qoder`, and `import continue` reclassify each file in their rules directory by name. The `agent-` and `skill-` prefixes count only in a file an older sync wrote, with the generated header or an `# Agent:` or `# Skill:` title. A hand-written `agent-<name>.md` stays a rule, also after sync rewrites it, because its rule spec exists.

| Source filename | Becomes |
|-----------------|---------|
| `agent-<name>.md` | `<agents>/<name>.md` |
| `skill-<name>.md` | `<skills>/<name>.md` |
| `<name>.md` | `<rules>/<name>.md` |
| `<scope>/<file>.md` | nested under the same `<scope>` in the destination |

Import strips the leading `# <heading>` block the adapter adds and adds a `name:` field in frontmatter.

{% <details summary="Rules directory per target"> %}

| Target | Rules directory |
|--------|-----------------|
| `cline` | `.clinerules/`, with `.cline/rules/` fallback |
| `windsurf` | `.devin/rules/`, with `.windsurf/rules/` fallback |
| `trae` | `.trae/rules/` |
| `qoder` | `.qoder/rules/` |
| `continue` | `.continue/rules/` |

{% </details> %}

### import reconcile

Plan how to bring later edits from a tool's skill folder into the source specs after an import:

```bash
agnostic-ai import reconcile \
  --base before-migration \
  --migrated migration-commit \
  --upstream other-branch \
  --map .cursor/skills=.agnostic-ai/skills
```

Flags: `--base`, `--migrated`, `--upstream`, `--map <native>=<source>` (repeat per native directory), `--json`. A plan with no rows ends with `no upstream skill changes to reconcile`, and `--quiet` prints only the rows. An unknown revision fails with its flag named and exit status 1.

{% <details summary="Reconcile flags"> %}

| Flag | Commit or path |
|------|----------------|
| `--base` | Holds the original tool skill folder. An ancestor of `--upstream` and `HEAD`. |
| `--migrated` | Holds the first complete source specs, so import's own changes are the baseline. An ancestor of `HEAD`, which supplies the current specs. |
| `--upstream` | The branch with later edits to the tool skill folder. |
| `--map <native>=<source>` | A native skill directory and `sources.skills`, separate and relative to the project directory, even when nested in a larger repository. Repeat per native directory. |
| `--json` | Print the four resolved commit IDs and an `entries` array of `action`, `source`, and `destination`. |

{% </details> %}

<details>
<summary>Reconcile row actions and conflicts</summary>

Each row reports `add`, `remove`, `update`, or `conflict`, followed by the tool and source paths. Assets and executable modes are included. Matching files are omitted. A conflict is one of:

- a concurrent source edit, deletion, or addition at an occupied destination
- a proposed file clashing with a surviving file above or below it (planned removals can allow a file-to-directory swap)
- a change to a destination several mapped sources own

</details>

Conflicts do not change the exit status.

<details>
<summary>Limits of import reconcile</summary>

- It compares file contents stored in Git without merging text.
- Only direct skill folders with `SKILL.md` and regular files are supported. Symlinks and special files stop planning.
- Every base file needs a source counterpart at `--migrated`.
- Commit changes in mapped trees first. Other uncommitted changes are fine.
- It only reports a plan for you to apply. It copies no files, restores no skills, and leaves the index alone.

</details>
